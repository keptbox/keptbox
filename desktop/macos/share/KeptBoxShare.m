// KeptBox in the Share menu of the Finder, Photos and other programs (ADR 0098). macOS runs this beside the one that shares, in a box of its
// own. It hands the files' places to the KeptBox program on its socket, starting it first where it does not run; the program asks where on
// the server they go, and sends them. What a program shares without a file of its own is first put in this box's temporary folder.

#import <Cocoa/Cocoa.h>
#include <pwd.h>
#include <sys/socket.h>
#include <sys/un.h>

@interface KeptBoxShare : NSViewController
@end

@implementation KeptBoxShare

- (void)loadView { // the program's own window asks: nothing is shown here
	self.view = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 1, 1)];
}

- (void)beginRequestWithExtensionContext:(NSExtensionContext *)context {
	[super beginRequestWithExtensionContext:context];
	NSMutableArray<NSItemProvider *> *all = [NSMutableArray new];
	for (NSExtensionItem *item in context.inputItems) [all addObjectsFromArray:item.attachments ?: @[]];
	NSMutableArray *paths = [NSMutableArray new]; // in the order chosen
	for (NSUInteger i = 0; i < all.count; i++) [paths addObject:NSNull.null];
	dispatch_group_t coming = dispatch_group_create();
	[self clean];
	[all enumerateObjectsUsingBlock:^(NSItemProvider *one, NSUInteger i, BOOL *stop) {
		dispatch_group_enter(coming);
		[self placeOf:one then:^(NSString *path) {
			@synchronized(paths) {
				if (path != nil) paths[i] = path;
			}
			dispatch_group_leave(coming);
		}];
	}];
	dispatch_group_notify(coming, dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
		[paths removeObject:NSNull.null];
		BOOL there = paths.count > 0 && [self hand:paths];
		dispatch_async(dispatch_get_main_queue(), ^{
			if (there)
				[context completeRequestReturningItems:@[] completionHandler:nil];
			else
				[context cancelRequestWithError:[NSError errorWithDomain:@"app.keptbox" code:1 userInfo:nil]];
		});
	});
}

// Where one shared thing is on the disk: its own file, or a copy of what the program gives.
- (void)placeOf:(NSItemProvider *)one then:(void (^)(NSString *))then {
	if ([one hasItemConformingToTypeIdentifier:@"public.file-url"]) {
		[one loadItemForTypeIdentifier:@"public.file-url" options:nil completionHandler:^(id got, NSError *error) {
			NSURL *url = [got isKindOfClass:NSData.class] ? [NSURL URLWithDataRepresentation:got relativeToURL:nil] : [got isKindOfClass:NSURL.class] ? got : nil;
			then(url.isFileURL ? url.filePathURL.path : nil);
		}];
		return;
	}
	NSString *type = one.registeredTypeIdentifiers.firstObject;
	if (type == nil) {
		then(nil);
		return;
	}
	[one loadFileRepresentationForTypeIdentifier:type completionHandler:^(NSURL *url, NSError *error) {
		if (url == nil) {
			then(nil);
			return;
		}
		NSURL *in = [[self kept] URLByAppendingPathComponent:NSUUID.UUID.UUIDString isDirectory:YES], *to = [in URLByAppendingPathComponent:url.lastPathComponent];
		NSFileManager *files = NSFileManager.defaultManager;
		BOOL ok = [files createDirectoryAtURL:in withIntermediateDirectories:YES attributes:nil error:nil] && [files copyItemAtURL:url toURL:to error:nil];
		then(ok ? to.path : nil);
	}];
}

- (NSURL *)kept { return [[NSURL fileURLWithPath:NSTemporaryDirectory()] URLByAppendingPathComponent:@"shared" isDirectory:YES]; }

- (void)clean { // copies of two days ago: sent by now, or never
	NSFileManager *files = NSFileManager.defaultManager;
	for (NSURL *u in [files contentsOfDirectoryAtURL:[self kept] includingPropertiesForKeys:@[ NSURLCreationDateKey ] options:0 error:nil]) {
		NSDate *made = nil;
		if ([u getResourceValue:&made forKey:NSURLCreationDateKey error:nil] && made != nil && made.timeIntervalSinceNow < -2 * 86400) [files removeItemAtURL:u error:nil];
	}
}

// hand gives the program the places, starting it where it does not run.
- (BOOL)hand:(NSArray<NSString *> *)paths {
	NSMutableData *say = [[NSJSONSerialization dataWithJSONObject:@{@"op" : @"send", @"paths" : paths} options:0 error:nil] mutableCopy];
	[say appendBytes:"\n" length:1];
	for (int i = 0; i < 80; i++) {
		int fd = [self line];
		if (fd >= 0) {
			BOOL ok = [self say:say on:fd];
			close(fd);
			return ok;
		}
		if (i == 0) {
			// KeptBox.app/Contents/PlugIns/KeptBoxShare.appex
			NSURL *app = NSBundle.mainBundle.bundleURL.URLByDeletingLastPathComponent.URLByDeletingLastPathComponent.URLByDeletingLastPathComponent;
			[NSWorkspace.sharedWorkspace openApplicationAtURL:app configuration:[NSWorkspaceOpenConfiguration configuration] completionHandler:nil];
		}
		usleep(250000);
	}
	return NO;
}

- (int)line {
	int fd = socket(AF_UNIX, SOCK_STREAM, 0), yes = 1;
	if (fd < 0) return -1;
	struct sockaddr_un to = {.sun_family = AF_UNIX};
	struct passwd *me = getpwuid(getuid()); // the person's own home: NSHomeDirectory is this extension's box
	int n = me ? snprintf(to.sun_path, sizeof to.sun_path, "%s/Library/Application Support/KeptBox/run/desktop.sock", me->pw_dir) : 0;
	struct timeval most = {.tv_sec = 5};
	setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &yes, sizeof yes);
	setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &most, sizeof most);
	setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &most, sizeof most);
	if (n > 0 && n < (int)sizeof to.sun_path && connect(fd, (struct sockaddr *)&to, sizeof to) == 0) return fd;
	close(fd);
	return -1;
}

- (BOOL)say:(NSData *)what on:(int)fd {
	const char *at = what.bytes;
	for (size_t left = what.length; left > 0;) {
		ssize_t n = write(fd, at, left);
		if (n <= 0) return NO;
		at += n;
		left -= (size_t)n;
	}
	NSMutableData *heard = [NSMutableData new];
	char some[4096];
	for (;;) { // it says the kept folders first
		ssize_t n = read(fd, some, sizeof some);
		if (n <= 0) return NO;
		[heard appendBytes:some length:(NSUInteger)n];
		NSString *all = [[NSString alloc] initWithData:heard encoding:NSUTF8StringEncoding];
		for (NSString *l in [all componentsSeparatedByString:@"\n"]) {
			NSDictionary *m = l.length ? [NSJSONSerialization JSONObjectWithData:[l dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil] : nil;
			if ([m[@"op"] isEqual:@"ok"]) return YES;
			if ([m[@"op"] isEqual:@"error"]) return NO;
		}
	}
}

@end
