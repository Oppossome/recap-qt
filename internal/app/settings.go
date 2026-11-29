package app

import (
	"context"
	"log/slog"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/gui/settings"
	"github.com/Oppossome/goshot/internal/platform/autostart"
)

// ShowSettings opens the settings window for the config at path and blocks
// until it closes. onSaved (optional) receives each saved config.
func ShowSettings(ctx context.Context, path string, cfg config.Config, onSaved func(config.Config)) error {
	login, err := autostart.Enabled()
	if err != nil {
		slog.Warn("could not read the start-at-login state; showing it as off", "err", err)
	}
	return settings.Show(ctx, settings.Options{Path: path, Config: cfg, StartAtLogin: login, OnSaved: onSaved})
}
