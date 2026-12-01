package placement

import (
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/godbus/dbus/v5"
)

//go:embed kwin/placement.js
var placementScript []byte

const (
	kwinBus          = "org.kde.KWin"
	kwinScripting    = dbus.ObjectPath("/Scripting")
	kwinScriptingIfc = "org.kde.kwin.Scripting"
	kwinPluginName   = "recap-qt-placement"
)

// kwinScript is a loaded KWin placement script.
type kwinScript struct {
	conn *dbus.Conn
	path string
}

// loadKWinScript installs recap-qt's placement script into the running KWin.
// Call Unload when recap-qt no longer shows popups.
func loadKWinScript() (*kwinScript, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("connect to session bus: %w", err)
	}
	s := &kwinScript{conn: conn}
	if err := s.load(); err != nil {
		_ = s.Unload()
		return nil, err
	}
	return s, nil
}

func (s *kwinScript) load() error {
	f, err := os.CreateTemp("", "recap-qt-placement-*.js")
	if err != nil {
		return fmt.Errorf("write kwin script: %w", err)
	}
	s.path = f.Name()
	_, werr := f.Write(placementScript)
	if err := errors.Join(werr, f.Close()); err != nil {
		return fmt.Errorf("write kwin script: %w", err)
	}

	scripting := s.conn.Object(kwinBus, kwinScripting)
	// A previous recap-qt run may have crashed without unloading.
	if err := scripting.Call(kwinScriptingIfc+".unloadScript", 0, kwinPluginName).Err; err != nil {
		return fmt.Errorf("kwin unloadScript: %w", err)
	}
	var id int32
	if err := scripting.Call(kwinScriptingIfc+".loadScript", 0, s.path, kwinPluginName).Store(&id); err != nil {
		return fmt.Errorf("kwin loadScript: %w", err)
	}
	if id < 0 {
		return fmt.Errorf("kwin loadScript rejected %s", s.path)
	}
	scriptPath := dbus.ObjectPath(fmt.Sprintf("/Scripting/Script%d", id))
	if err := s.conn.Object(kwinBus, scriptPath).Call("org.kde.kwin.Script.run", 0).Err; err != nil {
		return fmt.Errorf("kwin run script %d: %w", id, err)
	}
	slog.Debug("loaded kwin placement script", "id", id)
	return nil
}

// Unload removes the script from KWin and deletes its temporary file.
func (s *kwinScript) Unload() error {
	var errs []error
	if err := s.conn.Object(kwinBus, kwinScripting).Call(kwinScriptingIfc+".unloadScript", 0, kwinPluginName).Err; err != nil {
		errs = append(errs, fmt.Errorf("kwin unloadScript: %w", err))
	}
	if s.path != "" {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("remove kwin script: %w", err))
		}
	}
	if err := s.conn.Close(); err != nil {
		errs = append(errs, fmt.Errorf("close session bus: %w", err))
	}
	return errors.Join(errs...)
}
