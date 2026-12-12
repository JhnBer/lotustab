//go:build darwin

package syslocale

/*
#cgo CFLAGS: -x objective-c -mmacosx-version-min=10.13
#cgo LDFLAGS: -framework Foundation

#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

// The user's list from System Settings → Language & Region (or this app's
// per-app override). Unlike NSBundle.preferredLocalizations it does not depend
// on which localizations the app bundle declares.
static char *lotusPreferredLanguages(void) {
	@autoreleasepool {
		NSString *joined = [[NSLocale preferredLanguages] componentsJoinedByString:@"\n"];
		const char *utf8 = [joined UTF8String];
		return utf8 == NULL ? NULL : strdup(utf8);
	}
}
*/
import "C"

import (
	"strings"
	"unsafe"
)

func preferred() []string {
	raw := C.lotusPreferredLanguages()
	if raw == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(raw))
	return strings.Split(C.GoString(raw), "\n")
}
