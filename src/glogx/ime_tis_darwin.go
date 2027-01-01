//go:build darwin && cgo

// TIS (Text Input Source, HIToolbox) の直接呼び出しと、HIToolbox の設定の読み取り。現在ソースの取得と任意ソースへの切替を
// fork なしで行う。切替結果の確認とリトライは ime.go が担当する。
package main

/*
#cgo LDFLAGS: -framework Carbon
#include <stdlib.h>
#include <Carbon/Carbon.h>

// 戻り値は呼び出し側が free する。
static char *glogxCopyUTF8(CFStringRef s) {
	if (s == NULL) {
		return NULL;
	}
	CFIndex len = CFStringGetMaximumSizeForEncoding(CFStringGetLength(s), kCFStringEncodingUTF8) + 1;
	char *out = malloc(len);
	if (out != NULL && !CFStringGetCString(s, out, len, kCFStringEncodingUTF8)) {
		free(out);
		out = NULL;
	}
	return out;
}

static char *glogxTISCurrentSourceID(void) {
	TISInputSourceRef src = TISCopyCurrentKeyboardInputSource();
	if (src == NULL) {
		return NULL;
	}
	char *out = glogxCopyUTF8((CFStringRef)TISGetInputSourceProperty(src, kTISPropertyInputSourceID));
	CFRelease(src);
	return out;
}

static char *glogxLastSelectedLayout(void) {
	CFArrayRef history = CFPreferencesCopyAppValue(CFSTR("AppleInputSourceHistory"), CFSTR("com.apple.HIToolbox"));
	if (history == NULL) {
		return NULL;
	}
	char *out = NULL;
	if (CFGetTypeID(history) == CFArrayGetTypeID() && CFArrayGetCount(history) > 0) {
		CFDictionaryRef last = CFArrayGetValueAtIndex(history, 0);
		if (CFGetTypeID(last) == CFDictionaryGetTypeID()) {
			CFStringRef name = CFDictionaryGetValue(last, CFSTR("KeyboardLayout Name"));
			if (name != NULL && CFGetTypeID(name) == CFStringGetTypeID()) {
				out = glogxCopyUTF8(name);
			}
		}
	}
	CFRelease(history);
	return out;
}

static int glogxTISSelectSourceID(const char *cid) {
	CFStringRef sid = CFStringCreateWithCString(NULL, cid, kCFStringEncodingUTF8);
	if (sid == NULL) {
		return -1;
	}
	CFMutableDictionaryRef filter = CFDictionaryCreateMutable(
		NULL, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionaryAddValue(filter, kTISPropertyInputSourceID, sid);
	CFArrayRef list = TISCreateInputSourceList(filter, false);
	CFRelease(filter);
	CFRelease(sid);
	if (list == NULL) {
		return -2;
	}
	int rc = -3; // 該当ソースなし
	if (CFArrayGetCount(list) > 0) {
		TISInputSourceRef src = (TISInputSourceRef)CFArrayGetValueAtIndex(list, 0);
		rc = (int)TISSelectInputSource(src); // noErr = 0
	}
	CFRelease(list);
	return rc;
}
*/
import "C"

import "unsafe"

// takeCString は C が確保した文字列を Go へ写して解放する。NULL なら ok=false。
func takeCString(p *C.char) (s string, ok bool) {
	if p == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), true
}

// tisCurrentSourceID は現在の入力ソース ID を fork なしで返す。取れないときは ok=false
// (呼び出し側が切替失敗として扱う)。
func tisCurrentSourceID() (id string, ok bool) {
	return takeCString(C.glogxTISCurrentSourceID())
}

// hiToolboxLastSelectedLayout は最後に選ばれたキーボードレイアウトの名前。最後に選ばれたのが入力メソッドか、設定を読めなければ空。
func hiToolboxLastSelectedLayout() string {
	name, _ := takeCString(C.glogxLastSelectedLayout())
	return name
}

// tisSelectSourceID は指定 ID への切替要求を発行する。false = 失敗 (該当ソースなし・
// select エラー)。反映確認は呼び出し側 (ime.go の confirm ループ) が行う。
func tisSelectSourceID(id string) bool {
	cid := C.CString(id)
	defer C.free(unsafe.Pointer(cid))
	return C.glogxTISSelectSourceID(cid) == 0
}
