package capture

import (
	"context"
	"errors"
	"image"
	"testing"
)

type fakeCapturer struct {
	name   string
	err    error
	closed bool
}

func (f *fakeCapturer) Name() string { return f.name }
func (f *fakeCapturer) Close() error { f.closed = true; return nil }
func (f *fakeCapturer) Windows(context.Context) ([]Window, error) {
	return nil, ErrUnsupported
}

func (f *fakeCapturer) CaptureScreens(context.Context) ([]Shot, error) {
	if f.err != nil {
		return nil, f.err
	}
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	return []Shot{{Name: f.name, Bounds: img.Rect, Image: img}}, nil
}

func fakeOpener(fakes map[Backend]*fakeCapturer, openErrs map[Backend]error) func(Backend) (Capturer, error) {
	return func(b Backend) (Capturer, error) {
		if err := openErrs[b]; err != nil {
			return nil, err
		}
		return fakes[b], nil
	}
}

func TestParseBackend(t *testing.T) {
	if b, err := ParseBackend("kwin"); err != nil || b != BackendKWin {
		t.Fatalf("got %v, %v", b, err)
	}
	if _, err := ParseBackend("nope"); err == nil {
		t.Fatal("expected error")
	}
}

func TestFallbackOnKWinNotAuthorized(t *testing.T) {
	kwin := &fakeCapturer{name: "kwin", err: ErrKWinNotAuthorized}
	portal := &fakeCapturer{name: "portal"}
	f, err := newFallbackCapturer([]Backend{BackendKWin, BackendPortal},
		fakeOpener(map[Backend]*fakeCapturer{BackendKWin: kwin, BackendPortal: portal}, nil))
	if err != nil {
		t.Fatal(err)
	}
	shots, err := f.CaptureScreens(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if shots[0].Name != "portal" || f.Name() != "portal" || !kwin.closed {
		t.Fatalf("expected switch to portal; shot=%q current=%q kwinClosed=%v", shots[0].Name, f.Name(), kwin.closed)
	}
}

func TestFallbackDoesNotHideOtherErrors(t *testing.T) {
	boom := errors.New("boom")
	kwin := &fakeCapturer{name: "kwin", err: boom}
	f, err := newFallbackCapturer([]Backend{BackendKWin, BackendPortal},
		fakeOpener(map[Backend]*fakeCapturer{BackendKWin: kwin, BackendPortal: {name: "portal"}}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.CaptureScreens(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("got %v, want boom", err)
	}
	if f.Name() != "kwin" {
		t.Fatalf("should not have switched, current=%s", f.Name())
	}
}

func TestFallbackSkipsBackendsThatFailToOpen(t *testing.T) {
	portal := &fakeCapturer{name: "portal"}
	f, err := newFallbackCapturer([]Backend{BackendKWin, BackendPortal},
		fakeOpener(map[Backend]*fakeCapturer{BackendPortal: portal},
			map[Backend]error{BackendKWin: errors.New("no dbus")}))
	if err != nil || f.Name() != "portal" {
		t.Fatalf("got %v, %v", f, err)
	}
	if _, err := newFallbackCapturer([]Backend{BackendKWin},
		fakeOpener(nil, map[Backend]error{BackendKWin: errors.New("no dbus")})); err == nil {
		t.Fatal("expected error when every backend fails to open")
	}
}
