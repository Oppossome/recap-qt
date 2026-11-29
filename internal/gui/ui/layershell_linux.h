#ifndef GOSHOT_LAYERSHELL_H
#define GOSHOT_LAYERSHELL_H
#ifdef __cplusplus
extern "C" {
#endif

/* Anchor bits match LayerShellQt::Window::Anchor. */
enum { GOSHOT_ANCHOR_TOP = 1, GOSHOT_ANCHOR_BOTTOM = 2, GOSHOT_ANCHOR_LEFT = 4, GOSHOT_ANCHOR_RIGHT = 8 };

int goshot_layer_supported(void);
void goshot_layer_make(void *window, const char *scope, int anchors, int left, int right, int top, int bottom,
                       int keyboard, int exclusive_zone);
void goshot_layer_anchor(void *window, int anchors, int left, int right, int top, int bottom);
void goshot_layer_keyboard(void *window, int keyboard);
void goshot_layer_screen(void *window, void *screen);

#ifdef __cplusplus
}
#endif
#endif
