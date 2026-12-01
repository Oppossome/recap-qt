// A small bridge from Go to LayerShellQt, which is C++ only. Every function
// takes the QWindow* behind a QWidget (QWidget::windowHandle()).
#include <QGuiApplication>
#include <QMargins>
#include <QScreen>
#include <QString>
#include <QWindow>
#include <LayerShellQt/window.h>
#include <dlfcn.h>
#include <cstring>
#include <wayland-client-core.h>

#include "layershell_linux.h"

using LayerShellQt::Window;

// libwayland-client is reached through dlsym rather than linked, so recap-qt
// has no build or load dependency on it: on Wayland Qt's platform plugin
// has loaded it by the time this runs, and elsewhere the lookup fails and
// layer shell is reported unsupported.
struct WaylandFns {
	decltype(&wl_display_create_queue) create_queue;
	decltype(&wl_event_queue_destroy) queue_destroy;
	decltype(&wl_proxy_create_wrapper) create_wrapper;
	decltype(&wl_proxy_wrapper_destroy) wrapper_destroy;
	decltype(&wl_proxy_set_queue) set_queue;
	decltype(&wl_proxy_get_version) get_version;
	decltype(&wl_proxy_marshal_flags) marshal_flags;
	decltype(&wl_proxy_add_listener) add_listener;
	decltype(&wl_proxy_destroy) destroy;
	decltype(&wl_display_roundtrip_queue) roundtrip_queue;
	const wl_interface *registry_interface;
};

template <typename T> static bool lookup(T &fn, const char *name) {
	fn = reinterpret_cast<T>(dlsym(RTLD_DEFAULT, name));
	return fn != nullptr;
}

static bool load_wayland(WaylandFns &f) {
	f.registry_interface = static_cast<const wl_interface *>(dlsym(RTLD_DEFAULT, "wl_registry_interface"));
	return f.registry_interface != nullptr && lookup(f.create_queue, "wl_display_create_queue") &&
	       lookup(f.queue_destroy, "wl_event_queue_destroy") && lookup(f.create_wrapper, "wl_proxy_create_wrapper") &&
	       lookup(f.wrapper_destroy, "wl_proxy_wrapper_destroy") && lookup(f.set_queue, "wl_proxy_set_queue") &&
	       lookup(f.get_version, "wl_proxy_get_version") && lookup(f.marshal_flags, "wl_proxy_marshal_flags") &&
	       lookup(f.add_listener, "wl_proxy_add_listener") && lookup(f.destroy, "wl_proxy_destroy") &&
	       lookup(f.roundtrip_queue, "wl_display_roundtrip_queue");
}

// wl_registry events: global(name, interface, version) and global_remove(name).
static void registry_global(void *data, void *, uint32_t, const char *iface, uint32_t) {
	if (std::strcmp(iface, "zwlr_layer_shell_v1") == 0) {
		*static_cast<bool *>(data) = true;
	}
}

static void registry_remove(void *, void *, uint32_t) {}

// WL_DISPLAY_GET_REGISTRY, the wl_display request that creates a registry.
static const uint32_t display_get_registry = 1;

// recapqt_layer_supported lists the compositor's globals on a private event
// queue, so Qt's own queue is not dispatched from here.
int recapqt_layer_supported(void) {
	auto *native = qGuiApp->nativeInterface<QNativeInterface::QWaylandApplication>();
	WaylandFns f;
	if (native == nullptr || native->display() == nullptr || !load_wayland(f)) {
		return 0;
	}
	wl_display *display = native->display();
	wl_event_queue *queue = f.create_queue(display);
	auto *wrapped = static_cast<wl_proxy *>(f.create_wrapper(display));
	f.set_queue(wrapped, queue);
	wl_proxy *registry = f.marshal_flags(wrapped, display_get_registry, f.registry_interface,
	                                     f.get_version(wrapped), 0, nullptr);
	static void (*const listener[])(void) = {
		reinterpret_cast<void (*)(void)>(registry_global),
		reinterpret_cast<void (*)(void)>(registry_remove),
	};
	bool found = false;
	f.add_listener(registry, const_cast<void (**)(void)>(listener), &found);
	f.roundtrip_queue(display, queue);
	f.destroy(registry);
	f.wrapper_destroy(wrapped);
	f.queue_destroy(queue);
	return found ? 1 : 0;
}

void recapqt_layer_make(void *window, const char *scope, int anchors, int left, int right, int top, int bottom,
                       int keyboard, int exclusive_zone) {
	Window *ls = Window::get(static_cast<QWindow *>(window));
	ls->setScope(QString::fromUtf8(scope));
	// recap-qt's surfaces always sit above normal windows and panels.
	ls->setLayer(Window::LayerOverlay);
	recapqt_layer_anchor(window, anchors, left, right, top, bottom);
	recapqt_layer_keyboard(window, keyboard);
	ls->setExclusiveZone(exclusive_zone);
	// Without a screen set, use the output the user is on.
	ls->setWantsToBeOnActiveScreen(true);
}

void recapqt_layer_anchor(void *window, int anchors, int left, int right, int top, int bottom) {
	Window *ls = Window::get(static_cast<QWindow *>(window));
	ls->setAnchors(Window::Anchors(anchors));
	ls->setMargins(QMargins(left, top, right, bottom));
}

void recapqt_layer_keyboard(void *window, int keyboard) {
	Window::get(static_cast<QWindow *>(window))
		->setKeyboardInteractivity(static_cast<Window::KeyboardInteractivity>(keyboard));
}

void recapqt_layer_screen(void *window, void *screen) {
	Window *ls = Window::get(static_cast<QWindow *>(window));
	ls->setWantsToBeOnActiveScreen(false);
	ls->setScreen(static_cast<QScreen *>(screen));
}
