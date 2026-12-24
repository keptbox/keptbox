#import <Cocoa/Cocoa.h>
#import <FinderSync/FinderSync.h>

extern void keptAsked(int what);
extern char *keptMenuWord(char *english);
extern void keptChosen(char *folder);

@interface KeptEvents : NSObject
@end

@implementation KeptEvents
- (void)reopen:(NSAppleEventDescriptor *)event reply:(NSAppleEventDescriptor *)reply {
	keptAsked(0);
}
- (void)quit:(NSAppleEventDescriptor *)event reply:(NSAppleEventDescriptor *)reply {
	keptAsked(1);
}
@end

// keptListen takes over two things the system asks of a program: to be opened again while it runs, and to end. GLFW answers the second
// by closing the windows, which here only hides them: the Mac could then not be shut down.
void keptListen(void) {
	static KeptEvents *events;
	if (events != nil) return;
	events = [[KeptEvents alloc] init];
	NSAppleEventManager *m = [NSAppleEventManager sharedAppleEventManager];
	[m setEventHandler:events andSelector:@selector(reopen:reply:) forEventClass:kCoreEventClass andEventID:kAEReopenApplication];
	[m setEventHandler:events andSelector:@selector(quit:reply:) forEventClass:kCoreEventClass andEventID:kAEQuitApplication];
}

static void inTheirWords(NSMenu *menu) {
	for (NSMenuItem *item in menu.itemArray) {
		char *word = keptMenuWord((char *)item.title.UTF8String);
		NSString *title = word ? [NSString stringWithUTF8String:word] : nil;
		free(word);
		if (title != nil) {
			item.title = title;
			item.submenu.title = title; // what the menu bar shows
		}
		if (item.submenu != nil && item.submenu != NSApp.servicesMenu) inTheirWords(item.submenu);
	}
}

// keptMenus puts the program's own menus, which GLFW makes in English, into the person's language.
void keptMenus(void) {
	dispatch_async(dispatch_get_main_queue(), ^{ inTheirWords(NSApp.mainMenu); });
}

// keptInDock shows the program in the Dock and among those one switches between, or in the menu bar alone. Coming from the menu bar
// alone it is made the front one twice: the first time macOS leaves the other program's menus where its own belong.
void keptInDock(int on) {
	dispatch_async(dispatch_get_main_queue(), ^{
		BOOL was = [NSApp activationPolicy] == NSApplicationActivationPolicyRegular;
		[NSApp setActivationPolicy:on ? NSApplicationActivationPolicyRegular : NSApplicationActivationPolicyAccessory];
		if (!on) return;
		if (was) {
			[NSApp activateIgnoringOtherApps:YES];
			return;
		}
		[[NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.apple.dock"].firstObject activateWithOptions:0];
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 100 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
			[NSApp activateIgnoringOtherApps:YES];
		});
	});
}

void keptSay(const char *title, const char *text) {
	CFStringRef t = CFStringCreateWithCString(NULL, title, kCFStringEncodingUTF8);
	CFStringRef s = CFStringCreateWithCString(NULL, text, kCFStringEncodingUTF8);
	CFOptionFlags answer;
	CFUserNotificationDisplayAlert(0, kCFUserNotificationNoteAlertLevel, NULL, NULL, NULL, t, s, NULL, NULL, NULL, &answer);
	if (t) CFRelease(t);
	if (s) CFRelease(s);
}

// keptChoose opens the Mac's own window for choosing a folder. A folder chosen there is one the person let the program into: macOS asks
// nothing more, not for one in Documents either. A list of folders the program made itself would have it ask for each it only looks at.
void keptChoose(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSOpenPanel *panel = [NSOpenPanel openPanel];
		panel.canChooseFiles = NO;
		panel.canChooseDirectories = YES;
		panel.canCreateDirectories = YES;
		panel.allowsMultipleSelection = NO;
		panel.directoryURL = NSFileManager.defaultManager.homeDirectoryForCurrentUser; // by itself it begins in Documents, and macOS asks
		void (^done)(NSModalResponse) = ^(NSModalResponse answer) {
			NSString *folder = answer == NSModalResponseOK ? panel.URL.path.precomposedStringWithCanonicalMapping : @"";
			keptChosen((char *)folder.UTF8String);
		};
		if (NSApp.keyWindow != nil) [panel beginSheetModalForWindow:NSApp.keyWindow completionHandler:done];
		else [panel beginWithCompletionHandler:done];
	});
}

// The Finder's sidebar (ADR 0091). Apple has had this list of functions down as old since 10.11 and has given nothing in their place.
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"

static NSString *asCompared(NSURL *url) { return url.URLByResolvingSymlinksInPath.path.precomposedStringWithCanonicalMapping; }

static LSSharedFileListItemRef inSidebar(LSSharedFileListRef list, NSURL *folder) { // to be released
	UInt32 seed;
	NSArray *all = CFBridgingRelease(LSSharedFileListCopySnapshot(list, &seed));
	for (id one in all) {
		LSSharedFileListItemRef item = (__bridge LSSharedFileListItemRef)one;
		NSURL *url = CFBridgingRelease(LSSharedFileListItemCopyResolvedURL(item, kLSSharedFileListNoUserInteraction | kLSSharedFileListDoNotMountVolumes, NULL));
		if (url != nil && [asCompared(url) isEqual:asCompared(folder)]) return (LSSharedFileListItemRef)CFRetain(item);
	}
	return NULL;
}

// keptSidebar puts a folder last among the Finder's favourites, or takes it from them, and says whether it is as asked then.
int keptSidebar(const char *path, int on) {
	@autoreleasepool {
		NSURL *folder = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path] isDirectory:YES];
		LSSharedFileListRef list = LSSharedFileListCreate(NULL, kLSSharedFileListFavoriteItems, NULL);
		if (list == NULL) return 0;
		LSSharedFileListItemRef there = inSidebar(list, folder);
		if (on && there == NULL) {
			LSSharedFileListItemRef made = LSSharedFileListInsertItemURL(list, kLSSharedFileListItemLast, NULL, NULL, (__bridge CFURLRef)folder, NULL, NULL);
			if (made != NULL) CFRelease(made);
		} else if (!on && there != NULL) {
			LSSharedFileListItemRemove(list, there);
		}
		if (there != NULL) CFRelease(there);
		there = inSidebar(list, folder); // it says it did where it did not
		int as = (there != NULL) == (on != 0);
		if (there != NULL) CFRelease(there);
		CFRelease(list);
		return as;
	}
}
#pragma clang diagnostic pop

// keptFinderAllowed says whether the person has let the program's part into the Finder; keptFinderAsk opens where they do.
int keptFinderAllowed(void) { return FIFinderSyncController.isExtensionEnabled; }
void keptFinderAsk(void) {
	dispatch_async(dispatch_get_main_queue(), ^{ [FIFinderSyncController showExtensionManagementInterface]; });
}
