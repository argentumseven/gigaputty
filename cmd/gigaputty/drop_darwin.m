//go:build darwin && !ios && cgo

#import <AppKit/AppKit.h>
#import <objc/runtime.h>
#import "_cgo_export.h"

// Extend only the Gio content view. No overlay or hit testing is needed.
@interface GioView : NSView
@end
@interface GioView (CompareFiles) <NSDraggingDestination>
@end

static char dropKey;

void registerFileDrops(uintptr_t ref, uintptr_t token) {
    NSView *view = (__bridge NSView *)(void *)ref;
    CFRetain((__bridge CFTypeRef)view);
    objc_setAssociatedObject(view, &dropKey, @(token), OBJC_ASSOCIATION_RETAIN_NONATOMIC);
    [view registerForDraggedTypes:@[NSPasteboardTypeFileURL]];
}

void unregisterFileDrops(uintptr_t ref) {
    NSView *view = (__bridge_transfer NSView *)(void *)ref;
    [view unregisterDraggedTypes];
    objc_setAssociatedObject(view, &dropKey, nil, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
}

static NSString *filePath(NSPasteboardItem *item) {
    NSString *raw = [item stringForType:NSPasteboardTypeFileURL];
    if (!raw) return nil;
    NSURL *url = [NSURL URLWithString:raw];
    if (!url.isFileURL || url.user || url.password || url.port || url.query || url.fragment ||
        (url.host.length && [url.host caseInsensitiveCompare:@"localhost"] != NSOrderedSame)) return nil;
    return url.path;
}

static BOOL drag(NSView *view, id<NSDraggingInfo> sender, int count) {
    uintptr_t token = [objc_getAssociatedObject(view, &dropKey) unsignedLongLongValue];
    if (count == -2 || !(sender.draggingSourceOperationMask & NSDragOperationCopy)) {
        finderDrag(token, 0, 0, -2, NULL, NULL);
        return NO;
    }
    NSPoint p = [view convertPoint:sender.draggingLocation fromView:nil];
    if (!view.isFlipped) p.y = NSHeight(view.bounds) - p.y;
    CGFloat scale = view.window.backingScaleFactor;
    NSString *a = nil, *b = nil;
    if (count == 0) {
        NSArray<NSPasteboardItem *> *items = sender.draggingPasteboard.pasteboardItems;
        count = (int)MIN(items.count, 3);
        if (count == 1 || count == 2) a = filePath(items[0]);
        if (count == 2) b = filePath(items[1]);
    }
    return finderDrag(token, (int)(p.x*scale), (int)(p.y*scale), count, (char *)a.fileSystemRepresentation, (char *)b.fileSystemRepresentation) != 0;
}

@implementation GioView (CompareFiles)
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)sender {
    return drag(self, sender, -1) ? NSDragOperationCopy : NSDragOperationNone;
}
- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)sender {
    return [self draggingEntered:sender];
}
- (void)draggingExited:(id<NSDraggingInfo>)sender {
    drag(self, sender, -2);
}
- (BOOL)performDragOperation:(id<NSDraggingInfo>)sender {
    return drag(self, sender, 0);
}
@end

void askForAttention(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp requestUserAttention:NSCriticalRequest];
    });
}
