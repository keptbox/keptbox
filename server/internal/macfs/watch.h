#include <CoreServices/CoreServices.h>
#include <stdint.h>
#include <stdlib.h>

typedef struct {
	FSEventStreamRef stream;
	dispatch_queue_t queue;
} macfsStream;

macfsStream *macfsStart(const char *path, uintptr_t handle);
void macfsStop(macfsStream *s);
