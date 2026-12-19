package service

import "testing"

func TestSystemQuitRequestIsConsumedOnce(t *testing.T) {
	consumeSystemQuitRequested()
	t.Cleanup(func() { consumeSystemQuitRequested() })
	markSystemQuitRequested()
	if !consumeSystemQuitRequested() {
		t.Fatal("marked system quit was not observed")
	}
	if consumeSystemQuitRequested() {
		t.Fatal("system quit flag was not cleared after consumption")
	}
}
