package openal

/*
#include <stdlib.h>
#include "local.h"

typedef ALCboolean (*barnardSetThreadContextFn)(ALCcontext *context);

static barnardSetThreadContextFn barnardSetThreadContext = NULL;

static int barnardLoadSetThreadContext(void) {
	if (barnardSetThreadContext != NULL) {
		return 1;
	}
	if (!alcIsExtensionPresent(NULL, "ALC_EXT_thread_local_context")) {
		return 0;
	}
	barnardSetThreadContext = (barnardSetThreadContextFn)alcGetProcAddress(NULL, "alcSetThreadContext");
	return barnardSetThreadContext != NULL;
}

static int barnardCallSetThreadContext(ALCcontext *context) {
	if (!barnardLoadSetThreadContext()) {
		return 0;
	}
	return barnardSetThreadContext(context) != ALC_FALSE;
}
*/
import "C"

// ActivateThread makes the context current for the calling OS thread only
// (ALC_EXT_thread_local_context). Unlike Activate, it does not change the
// context other threads use, so a second device (for example one that plays
// event sounds) can run beside a stream that owns the process-wide context.
// It returns false when the OpenAL library lacks the extension. The caller
// must hold its OS thread (runtime.LockOSThread) for as long as it uses the
// context.
func (self *Context) ActivateThread() bool {
	return C.barnardCallSetThreadContext(self.cHandle()) != 0
}

// ClearThreadContext removes the calling thread's own context, so the thread
// falls back to the process-wide context again.
func ClearThreadContext() bool {
	return C.barnardCallSetThreadContext(nil) != 0
}

// DirectChannels is AL_DIRECT_CHANNELS_SOFT (AL_SOFT_direct_channels). Set to
// 1 on a source, a stereo buffer's left channel goes straight to the left
// speaker and its right channel to the right one, without the virtual
// speaker placement or HRTF that would otherwise mix a little of each side
// into the other.
const DirectChannels = 0x1033

// SetDirectChannels plays the source's channels straight to the matching
// output channels. Libraries without the extension ignore it.
func (self Source) SetDirectChannels(on bool) {
	v := int32(0)
	if on {
		v = 1
	}
	self.Seti(DirectChannels, v)
	_ = getError() // an OpenAL without the extension reports AL_INVALID_ENUM
}
