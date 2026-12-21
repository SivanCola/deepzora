package service

import "testing"

func TestTrayCommonMenuLabelsCoverLocales(t *testing.T) {
	zh := trayMenuLabels("zh")
	if zh.openTitle != "打开" || zh.quitTitle != "退出" {
		t.Fatalf("Chinese tray labels = %+v", zh)
	}
	en := trayMenuLabels("en")
	if en.openTitle != "Open" || en.quitTitle != "Quit" || en.openTooltip != "Open the Deepzora window" {
		t.Fatalf("English tray labels = %+v", en)
	}
	fallback := trayMenuLabels("zh-CN")
	if fallback.openTitle != "Open" || fallback.quitTitle != "Quit" {
		t.Fatalf("unrecognized locale = %+v, want English fallback", fallback)
	}
}
