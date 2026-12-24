// KeptBox in the Finder (ADR 0091): each file and folder in a kept folder carries a small mark that says whether it is on the server, and
// the right-click menu leads to it there. The Finder runs this beside itself, in a box of its own; it knows nothing but what the KeptBox
// program tells it on its socket, one JSON object a line (server/internal/desktop/socket_unix.go). With no program running, or with the
// marks turned off in its settings, the program names no folders and nothing is marked.

#import <Cocoa/Cocoa.h>
#import <FinderSync/FinderSync.h>
#include <fcntl.h>
#include <pwd.h>
#include <sys/socket.h>
#include <sys/un.h>

static NSString *said(NSString *english) {
	static NSDictionary *tr;
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		if ([NSLocale.preferredLanguages.firstObject hasPrefix:@"tr"])
			tr = @{
				@"Kept on the server" : @"Sunucuda yedekli",
				@"Not on the server yet" : @"Henüz sunucuda değil",
				@"Waiting: the sync is paused" : @"Bekliyor: eşitleme duraklatıldı",
				@"A conflict copy: both versions kept" : @"Çakışma kopyası: iki sürüm de saklandı",
				@"Cannot be kept: a link, or a name the server refuses" : @"Yedeklenemiyor: bağlantı ya da sunucunun kabul etmediği bir ad",
				@"Open on the web" : @"Web'de aç",
				@"Share…" : @"Paylaş…",
				@"Version history…" : @"Sürüm geçmişi…",
				@"Sync now" : @"Şimdi eşitle",
			};
	});
	return tr[english] ?: english;
}

@interface KeptBoxFinder : FIFinderSync
@end

@implementation KeptBoxFinder {
	dispatch_source_t _line;
	NSMutableData *_heard;
	NSArray<NSString *> *_folders;
	NSMutableDictionary<NSString *, NSString *> *_marks; // of what a window shows, or showed
	NSMutableSet<NSString *> *_asked;
	NSTimeInterval _wait;
}

- (instancetype)init {
	if ((self = [super init])) {
		_marks = [NSMutableDictionary new];
		_asked = [NSMutableSet new];
		_folders = @[];
		_wait = 1;
		[self badge:@"kept" named:@"checkmark" colour:NSColor.systemGreenColor says:@"Kept on the server"];
		[self badge:@"going" named:@"arrow.triangle.2.circlepath" colour:NSColor.systemBlueColor says:@"Not on the server yet"];
		[self badge:@"paused" named:@"pause.fill" colour:NSColor.systemGrayColor says:@"Waiting: the sync is paused"];
		[self badge:@"conflict" named:@"exclamationmark" colour:NSColor.systemOrangeColor says:@"A conflict copy: both versions kept"];
		[self badge:@"problem" named:@"xmark" colour:NSColor.systemRedColor says:@"Cannot be kept: a link, or a name the server refuses"];
		FIFinderSyncController.defaultController.directoryURLs = [NSSet set];
		[self connect];
	}
	return self;
}

// A sign in white on a round ground, filling the picture: the Finder puts it at the corner itself, large and small.
- (void)badge:(NSString *)mark named:(NSString *)sign colour:(NSColor *)colour says:(NSString *)says {
	NSImage *drawn = [NSImage imageWithSize:NSMakeSize(320, 320) flipped:NO drawingHandler:^BOOL(NSRect all) {
		NSRect at = NSMakeRect(24, 24, 272, 272);
		[NSColor.whiteColor setFill];
		[[NSBezierPath bezierPathWithOvalInRect:NSInsetRect(at, -20, -20)] fill];
		[colour setFill];
		[[NSBezierPath bezierPathWithOvalInRect:at] fill];
		NSImageSymbolConfiguration *look = [[NSImageSymbolConfiguration configurationWithPointSize:160 weight:NSFontWeightBold]
			configurationByApplyingConfiguration:[NSImageSymbolConfiguration configurationWithPaletteColors:@[ NSColor.whiteColor ]]];
		NSImage *s = [[NSImage imageWithSystemSymbolName:sign accessibilityDescription:nil] imageWithSymbolConfiguration:look];
		CGFloat scale = MIN(164 / s.size.width, 164 / s.size.height);
		NSSize size = NSMakeSize(s.size.width * scale, s.size.height * scale);
		[s drawInRect:NSMakeRect(NSMidX(at) - size.width / 2, NSMidY(at) - size.height / 2, size.width, size.height)];
		return YES;
	}];
	[FIFinderSyncController.defaultController setBadgeImage:drawn label:said(says) forBadgeIdentifier:mark];
}

#pragma mark - The program

- (void)connect {
	int fd = socket(AF_UNIX, SOCK_STREAM, 0);
	struct sockaddr_un to = {.sun_family = AF_UNIX};
	struct passwd *me = getpwuid(getuid()); // the person's own home: NSHomeDirectory is this extension's box
	int n = me ? snprintf(to.sun_path, sizeof to.sun_path, "%s/Library/Application Support/KeptBox/run/desktop.sock", me->pw_dir) : 0;
	if (fd < 0 || n <= 0 || n >= (int)sizeof to.sun_path || connect(fd, (struct sockaddr *)&to, sizeof to) != 0) {
		if (fd >= 0) close(fd);
		[self again];
		return;
	}
	int yes = 1;
	setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &yes, sizeof yes);
	fcntl(fd, F_SETFL, O_NONBLOCK);
	_heard = [NSMutableData new];
	dispatch_source_t line = dispatch_source_create(DISPATCH_SOURCE_TYPE_READ, fd, 0, dispatch_get_main_queue());
	__weak KeptBoxFinder *weak = self;
	dispatch_source_set_event_handler(line, ^{ [weak read:fd]; });
	dispatch_source_set_cancel_handler(line, ^{ close(fd); });
	_line = line;
	dispatch_resume(line);
}

- (void)again { // less often each time
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(_wait * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{ [self connect]; });
	_wait = MIN(_wait * 2, 15);
}

- (void)lost {
	if (_line == nil) return;
	dispatch_source_cancel(_line);
	_line = nil;
	[_asked removeAllObjects];
	[self keep:@[]];
	[self again];
}

- (void)say:(NSDictionary *)what {
	if (_line == nil) return;
	NSMutableData *d = [[NSJSONSerialization dataWithJSONObject:what options:0 error:nil] mutableCopy];
	[d appendBytes:"\n" length:1];
	if (write((int)dispatch_source_get_handle(_line), d.bytes, d.length) != (ssize_t)d.length) [self lost]; // it does not listen
}

- (void)read:(int)fd {
	char some[16384];
	ssize_t n = read(fd, some, sizeof some);
	if (n < 0 && (errno == EAGAIN || errno == EINTR)) return;
	if (n <= 0) {
		[self lost];
		return;
	}
	_wait = 1;
	[_heard appendBytes:some length:(NSUInteger)n];
	for (;;) {
		const char *from = _heard.bytes, *end = memchr(from, '\n', _heard.length);
		if (end == NULL) break;
		NSData *one = [NSData dataWithBytes:from length:(NSUInteger)(end - from)];
		[_heard replaceBytesInRange:NSMakeRange(0, one.length + 1) withBytes:NULL length:0];
		id m = [NSJSONSerialization JSONObjectWithData:one options:0 error:nil];
		if ([m isKindOfClass:NSDictionary.class]) [self hear:m];
	}
}

- (void)hear:(NSDictionary *)m {
	NSString *op = m[@"op"], *path = m[@"path"];
	if ([op isEqual:@"folders"]) {
		[self keep:[m[@"folders"] isKindOfClass:NSArray.class] ? m[@"folders"] : @[]];
	} else if ([op isEqual:@"mark"] && path != nil) {
		[_asked removeObject:path];
		NSString *mark = m[@"mark"] ?: @"";
		if ([_marks[path] isEqual:mark] || ![self inside:path]) return;
		if (_marks.count > 50000) [_marks removeAllObjects]; // asked again as they are shown
		_marks[path] = mark;
		[FIFinderSyncController.defaultController setBadgeIdentifier:mark forURL:[NSURL fileURLWithPath:path]];
	} else if ([op isEqual:@"changed"] && path != nil) {
		for (NSString *p in _marks.allKeys)
			if ([self is:p in:path]) [self ask:p];
	}
}

- (BOOL)is:(NSString *)p in:(NSString *)folder {
	return [p isEqual:folder] || [p hasPrefix:[folder stringByAppendingString:@"/"]];
}

- (BOOL)inside:(NSString *)p {
	for (NSString *f in _folders)
		if ([self is:p in:f]) return YES;
	return NO;
}

- (void)keep:(NSArray<NSString *> *)folders {
	_folders = folders;
	for (NSString *p in _marks.allKeys) {
		if ([self inside:p]) continue;
		[FIFinderSyncController.defaultController setBadgeIdentifier:@"" forURL:[NSURL fileURLWithPath:p]];
		[_marks removeObjectForKey:p];
	}
	NSMutableSet *urls = [NSMutableSet new];
	for (NSString *f in folders) [urls addObject:[NSURL fileURLWithPath:f isDirectory:YES]];
	FIFinderSyncController.defaultController.directoryURLs = urls;
}

- (void)ask:(NSString *)path {
	if (_line == nil || [_asked containsObject:path]) return;
	[_asked addObject:path];
	[self say:@{@"op" : @"mark", @"path" : path}];
}

#pragma mark - The Finder

- (void)requestBadgeIdentifierForURL:(NSURL *)url {
	NSString *p = url.path;
	if (p == nil || ![self inside:p]) return;
	NSString *known = _marks[p];
	if (known != nil) [FIFinderSyncController.defaultController setBadgeIdentifier:known forURL:url];
	[self ask:p];
}

- (NSMenu *)menuForMenuKind:(FIMenuKind)kind {
	if (kind != FIMenuKindContextualMenuForItems && kind != FIMenuKindContextualMenuForContainer) return nil;
	NSArray<NSURL *> *chosen = FIFinderSyncController.defaultController.selectedItemURLs;
	NSURL *url = kind == FIMenuKindContextualMenuForContainer ? FIFinderSyncController.defaultController.targetedURL : chosen.count == 1 ? chosen[0] : nil;
	NSString *p = url.path, *mark = p ? _marks[p] : nil;
	if (p != nil && [_folders containsObject:p] && mark == nil) mark = @"kept"; // the kept folder itself, whose own mark was not shown yet
	if (_line == nil || mark.length == 0 || ![self inside:p]) return nil;
	NSNumber *dir = nil;
	[url getResourceValue:&dir forKey:NSURLIsDirectoryKey error:nil];
	BOOL top = [_folders containsObject:p], there = top || [mark isEqual:@"kept"] || [mark isEqual:@"conflict"];
	NSMenu *in = [[NSMenu alloc] initWithTitle:@""];
	in.autoenablesItems = NO;
	[in addItemWithTitle:said(@"Open on the web") action:@selector(web:) keyEquivalent:@""].enabled = there;
	if (!top) [in addItemWithTitle:said(@"Share…") action:@selector(share:) keyEquivalent:@""].enabled = there;
	if (!dir.boolValue) [in addItemWithTitle:said(@"Version history…") action:@selector(versions:) keyEquivalent:@""].enabled = there;
	[in addItemWithTitle:said(@"Sync now") action:@selector(sync:) keyEquivalent:@""];
	NSMenu *menu = [[NSMenu alloc] initWithTitle:@""];
	[menu addItemWithTitle:@"KeptBox" action:nil keyEquivalent:@""].submenu = in;
	return menu;
}

// The Finder makes the menu anew on its side: what was chosen is asked for again, not kept in the item.
- (void)see:(NSString *)see {
	FIFinderSyncController *c = FIFinderSyncController.defaultController;
	NSString *p = (c.selectedItemURLs.count == 1 ? c.selectedItemURLs[0] : c.targetedURL).path;
	if (p != nil) [self say:@{@"op" : @"open", @"path" : p, @"see" : see}];
}
- (void)web:(id)sender { [self see:@"web"]; }
- (void)share:(id)sender { [self see:@"share"]; }
- (void)versions:(id)sender { [self see:@"versions"]; }
- (void)sync:(id)sender { [self say:@{@"op" : @"sync"}]; }

@end
