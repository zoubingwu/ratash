package main

/*
#include <stdint.h>
uintptr_t ratash_watch_menu(void);
void ratash_unwatch_menu(uintptr_t token);
int ratash_speed(const uint8_t *icon, int size, const uint8_t *up, const uint8_t *down, uint8_t *out, int capacity);
*/
import "C"

// Pass only bounded, pointer-free buffers across the AppKit boundary.
func speedIcon(icon []byte, up, down string) []byte {
	var a, b [32]byte
	copy(a[:31], up)
	copy(b[:31], down)
	out := make([]byte, 16384)
	n := C.ratash_speed(
		(*C.uint8_t)(&icon[0]), C.int(len(icon)),
		(*C.uint8_t)(&a[0]), (*C.uint8_t)(&b[0]),
		(*C.uint8_t)(&out[0]), C.int(len(out)),
	)
	if n == 0 {
		return icon
	}
	return out[:n]
}

func popupTray(show func()) {
	token := C.ratash_watch_menu()
	defer C.ratash_unwatch_menu(token)
	show()
}
