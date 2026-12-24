//go:build darwin && cgo

#include "watch.h"
#include <dispatch/dispatch.h>

extern void macfsHeard(uintptr_t handle, size_t n, char **paths, uint32_t *flags);

static void heard(ConstFSEventStreamRef stream, void *handle, size_t n, void *paths,
                  const FSEventStreamEventFlags flags[], const FSEventStreamEventId ids[]) {
	macfsHeard((uintptr_t)handle, n, (char **)paths, (uint32_t *)flags);
}

// macfsStart hears of everything in the folder at path, on a queue of its own. Not with kFSEventStreamCreateFlagWatchRoot: for that the
// system opens each folder above it too, and has the person asked whether the program may into all of Documents.
macfsStream *macfsStart(const char *path, uintptr_t handle) {
	CFStringRef name = CFStringCreateWithFileSystemRepresentation(NULL, path);
	if (name == NULL) return NULL;
	CFArrayRef names = CFArrayCreate(NULL, (const void **)&name, 1, &kCFTypeArrayCallBacks);
	FSEventStreamContext context = {0, (void *)handle, NULL, NULL, NULL};
	FSEventStreamRef stream = FSEventStreamCreate(NULL, heard, &context, names, kFSEventStreamEventIdSinceNow, 0.2,
		kFSEventStreamCreateFlagFileEvents | kFSEventStreamCreateFlagNoDefer);
	CFRelease(names);
	CFRelease(name);
	if (stream == NULL) return NULL;
	macfsStream *s = malloc(sizeof *s);
	s->stream = stream;
	s->queue = dispatch_queue_create("app.keptbox.watch", DISPATCH_QUEUE_SERIAL);
	FSEventStreamSetDispatchQueue(stream, s->queue);
	if (!FSEventStreamStart(stream)) {
		FSEventStreamInvalidate(stream);
		FSEventStreamRelease(stream);
		dispatch_release(s->queue);
		free(s);
		return NULL;
	}
	return s;
}

static void end(void *stream) {
	FSEventStreamStop((FSEventStreamRef)stream);
	FSEventStreamInvalidate((FSEventStreamRef)stream);
	FSEventStreamRelease((FSEventStreamRef)stream);
}

// macfsStop ends it: on its own queue, so that nothing is being told any more once this is back.
void macfsStop(macfsStream *s) {
	dispatch_sync_f(s->queue, (void *)s->stream, end);
	dispatch_release(s->queue);
	free(s);
}
