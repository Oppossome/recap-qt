package capture

import "fmt"

var getenv = func(string) string { return "" }

func autoBackends(func(string) string) []Backend {
	return []Backend{BackendGDI}
}

func open(b Backend) (Capturer, error) {
	if b != BackendGDI {
		return nil, fmt.Errorf("capture backend %q is not available on Windows", b)
	}
	return newGDICapturer(), nil
}
