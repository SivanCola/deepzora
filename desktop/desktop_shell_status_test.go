package service

import "testing"

func TestDesktopShellStatusReportsTrayHealth(t *testing.T) {
	var nilApp *App
	if view := nilApp.GetDesktopShellStatus(); view.TrayState != "unavailable" || view.Reason != "shell_unavailable" {
		t.Fatalf("nil app status = %+v, want shell_unavailable", view)
	}
	app := &App{}
	if view := app.GetDesktopShellStatus(); view.TrayState != "probing" {
		t.Fatalf("default tray state = %+v, want probing", view)
	}
	app.setTrayHealth(nil, "ready", "")
	if view := app.GetDesktopShellStatus(); view.TrayState != "ready" || !view.BackgroundCloseAvailable || view.Reason != "" {
		t.Fatalf("ready status = %+v", view)
	}
	app.setTrayHealth(nil, "nonsense", "bad")
	if view := app.GetDesktopShellStatus(); view.TrayState != "unavailable" || view.Reason != "invalid_state" {
		t.Fatalf("invalid tray state = %+v, want unavailable/invalid_state", view)
	}
}
