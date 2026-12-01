package app

import (
	"context"
	"log/slog"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/gui/editor"
	"github.com/Oppossome/recap-qt/internal/gui/settings"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/history"
	"github.com/Oppossome/recap-qt/internal/platform/autostart"
)

// ShowSettings opens the settings window for the config at path and blocks
// until it closes. onSaved (optional) receives each saved config. store
// (optional) is History, for showing what it holds and clearing it.
func ShowSettings(ctx context.Context, path string, cfg config.Config, store *history.Store, onSaved func(config.Config)) error {
	login, err := autostart.Enabled()
	if err != nil {
		slog.Warn("could not read the start-at-login state; showing it as off", "err", err)
	}
	opts := settings.Options{
		Path: path, Config: cfg, StartAtLogin: login, OnSaved: onSaved,
		EditBeautify: func(current config.Beautify, saved func(config.Beautify)) {
			go editDefaultStyle(ctx, path, current, saved)
		},
	}
	if store != nil {
		opts.HistoryUsage, opts.ClearHistory = store.Usage, store.Clear
	}
	return settings.Show(ctx, opts)
}

// editDefaultStyle opens the editor on a sample screenshot with Beautify
// on, and stores the style the user leaves as the default. The Beautify
// switch the user set for captures is kept.
func editDefaultStyle(ctx context.Context, path string, current config.Beautify, saved func(config.Beautify)) {
	style, err := current.Style()
	if err != nil {
		notifyError(ctx, "The Beautify style in the settings is invalid", err)
		return
	}
	out, ok, err := editor.ShowWindow(ctx, editor.Input{Image: beautifySample(), Style: style, Beautify: true})
	if err != nil {
		slog.Error("edit beautify style", "err", err)
		notifyError(ctx, "Could not open the editor", err)
		return
	}
	if !ok {
		return
	}
	if err := storeBeautify(path, out.Style, current.Enabled); err != nil {
		notifyError(ctx, "Could not save the beautify style", err)
		return
	}
	b := config.BeautifyFromStyle(out.Style)
	b.Enabled = current.Enabled
	ui.Post(func() { saved(b) })
}
