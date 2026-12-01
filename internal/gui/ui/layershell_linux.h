#ifndef RECAPQT_LAYERSHELL_H
#define RECAPQT_LAYERSHELL_H
#ifdef __cplusplus
extern "C" {
#endif

/* Anchor bits match LayerShellQt::Window::Anchor. */
enum { RECAPQT_ANCHOR_TOP = 1, RECAPQT_ANCHOR_BOTTOM = 2, RECAPQT_ANCHOR_LEFT = 4, RECAPQT_ANCHOR_RIGHT = 8 };

int recapqt_layer_supported(void);
void recapqt_layer_make(void *window, const char *scope, int anchors, int left, int right, int top, int bottom,
                       int keyboard, int exclusive_zone);
void recapqt_layer_anchor(void *window, int anchors, int left, int right, int top, int bottom);
void recapqt_layer_keyboard(void *window, int keyboard);
void recapqt_layer_screen(void *window, void *screen);

#ifdef __cplusplus
}
#endif
#endif
