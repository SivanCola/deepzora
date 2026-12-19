package service

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExternalOpenerIconDataURLs(t *testing.T) {
	if got := externalOpenerIconDataURL(externalOpenerSpec{}); got != "" {
		t.Fatalf("empty icon source = %q, want empty", got)
	}
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "icon.png")
	if err := os.WriteFile(pngPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	got := externalOpenerIconFileDataURL(pngPath)
	if !strings.HasPrefix(got, "data:image/png;base64,") || len(got) <= len("data:image/png;base64,") {
		t.Fatalf("PNG icon = %q, want data URL", got)
	}
	svgPath := filepath.Join(dir, "icon.svg")
	if err := os.WriteFile(svgPath, []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := externalOpenerIconFileDataURL(svgPath); !strings.HasPrefix(got, "data:image/svg+xml;base64,") {
		t.Fatalf("SVG icon = %q, want SVG data URL", got)
	}
	unknownPath := filepath.Join(dir, "icon.bmp")
	if err := os.WriteFile(unknownPath, []byte("bmp"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := externalOpenerIconFileDataURL(unknownPath); got != "" {
		t.Fatalf("unsupported icon = %q, want empty", got)
	}
	if got := externalOpenerIconFileDataURL(filepath.Join(dir, "missing.png")); got != "" {
		t.Fatalf("missing icon = %q, want empty", got)
	}
	if got := externalOpenerPNGDataURL(nil); got != "" {
		t.Fatalf("empty PNG data = %q, want empty", got)
	}
	if got := externalOpenerPNGDataURL(buf.Bytes()); !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Fatalf("PNG bytes = %q, want data URL", got)
	}
}
