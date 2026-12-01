package app

import "context"

type platformProbes struct{}

func systemPlatformProbes() platformProbes { return platformProbes{} }

func sessionChecks(probes) []Check {
	return []Check{{Name: "desktop", Status: StatusInfo, Detail: "Windows"}}
}

func recordingChecks(_ context.Context, p probes) []Check {
	return []Check{toolCheck(p, "ffmpeg", StatusWarn, "install ffmpeg (winget install Gyan.FFmpeg) to record the screen")}
}

// clipboardChecks: Windows uses the native clipboard API.
func clipboardChecks(probes) []Check {
	return []Check{{Name: "clipboard", Status: StatusOK, Detail: "native"}}
}

func hotkeyChecks(probes) []Check {
	return []Check{{Name: "hotkeys", Status: StatusOK, Detail: "RegisterHotKey"}}
}

func portalChecks(context.Context, probes) []Check { return nil }
