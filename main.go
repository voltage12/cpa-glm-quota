// Package main implements the management-only C ABI 1 of CLIProxyAPI v8.
// No inference, scheduler, auth provider or usage observer is registered.
package main

/*
#include <stdint.h>
#include <stdlib.h>
typedef struct { void *ptr; size_t len; } buffer;
typedef struct {
    uint32_t abi_version;
    void *host_ctx;
    int (*call)(void*, const char*, const uint8_t*, size_t, buffer*);
    void (*free_buffer)(void*, size_t);
} host_api;
typedef struct {
    uint32_t abi_version;
    int (*call)(char*, uint8_t*, size_t, buffer*);
    void (*free_buffer)(void*, size_t);
    void (*shutdown)(void);
} plugin_api;
extern int glmCall(char*, uint8_t*, size_t, buffer*);
extern void glmFree(void*, size_t);
extern void glmShutdown(void);
static inline int setup(plugin_api *p) {
    if (!p) return 1;
    p->abi_version=1;
    p->call=glmCall; p->free_buffer=glmFree; p->shutdown=glmShutdown;
    return 0;
}
*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

func main() {}

//export cliproxy_plugin_init
func cliproxy_plugin_init(_ *C.host_api, p *C.plugin_api) C.int { return C.int(C.setup(p)) }

//export glmCall
func glmCall(method *C.char, input *C.uint8_t, n C.size_t, out *C.buffer) (ret C.int) {
	if out == nil {
		return 1
	}
	out.ptr, out.len = nil, 0
	defer func() {
		if recover() != nil {
			if out.ptr != nil {
				C.free(out.ptr)
			}
			ret = respond(out, nil, "internal_error")
		}
	}()
	if method == nil || n > 8<<20 || (n > 0 && input == nil) {
		return respond(out, nil, "invalid_request")
	}
	var raw []byte
	if n > 0 {
		raw = C.GoBytes(unsafe.Pointer(input), C.int(n))
	}
	value, err := handle(C.GoString(method), raw)
	if err != nil {
		return respond(out, nil, err.Error())
	}
	return respond(out, value, "")
}

func respond(out *C.buffer, result any, fail string) C.int {
	e := map[string]any{"ok": fail == ""}
	if fail != "" {
		e["error"] = map[string]string{"code": fail, "message": fail}
	} else {
		e["result"] = result
	}
	raw, err := json.Marshal(e)
	if err != nil {
		raw = []byte(`{"ok":false,"error":{"code":"encode_failed","message":"encode_failed"}}`)
		fail = "encode_failed"
	}
	out.ptr = C.CBytes(raw)
	out.len = C.size_t(len(raw))
	if fail != "" || out.ptr == nil {
		return 1
	}
	return 0
}

//export glmFree
func glmFree(p unsafe.Pointer, _ C.size_t) { C.free(p) }

//export glmShutdown
func glmShutdown() { state.reset(config{}) }
