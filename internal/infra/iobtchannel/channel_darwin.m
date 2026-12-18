// Manual retain/release: cgo compiles Objective-C without ARC, and every
// Betty .m file follows the same convention.
#if __has_feature(objc_arc)
#error "this file uses manual retain/release"
#endif

#import <Foundation/Foundation.h>
#import <IOBluetooth/IOBluetooth.h>
#include "channel_darwin.h"

// BettyOpenChannel is what IOBluetoothL2CAPChannel and
// IOBluetoothRFCOMMChannel share, declared once so calls on either are not
// ambiguous.
@protocol BettyOpenChannel <NSObject>
- (IOReturn)closeChannel;
- (IOReturn)writeSync:(void *)data length:(UInt16)length;
- (IOReturn)setDelegate:(id)delegate;
@end

// BettyChannel is an open L2CAP or RFCOMM channel and the data that has
// arrived on it. It is the channel's delegate for either kind.
@interface BettyChannel : NSObject <IOBluetoothL2CAPChannelDelegate, IOBluetoothRFCOMMChannelDelegate>
@property(retain) id<BettyOpenChannel> channel;
@property(retain) NSCondition *condition;
@property(retain) NSMutableData *buffer;
@property BOOL closed;
@end

@implementation BettyChannel
- (id)init {
	if ((self = [super init])) {
		self.condition = [[NSCondition new] autorelease];
		self.buffer = [NSMutableData data];
	}
	return self;
}

- (void)dealloc {
	[_channel release];
	[_condition release];
	[_buffer release];
	[super dealloc];
}

- (void)received:(void *)data length:(size_t)length {
	[self.condition lock];
	[self.buffer appendBytes:data length:length];
	[self.condition signal];
	[self.condition unlock];
}

- (void)markClosed {
	[self.condition lock];
	self.closed = YES;
	[self.condition broadcast];
	[self.condition unlock];
}

- (void)l2capChannelData:(IOBluetoothL2CAPChannel *)channel data:(void *)data length:(size_t)length {
	[self received:data length:length];
}
- (void)l2capChannelClosed:(IOBluetoothL2CAPChannel *)channel {
	[self markClosed];
}
- (void)rfcommChannelData:(IOBluetoothRFCOMMChannel *)channel data:(void *)data length:(size_t)length {
	[self received:data length:length];
}
- (void)rfcommChannelClosed:(IOBluetoothRFCOMMChannel *)channel {
	[self markClosed];
}
@end

static NSMutableDictionary *channels;
static long long nextID = 1;
static NSLock *channelsLock;

static void initializeChannels(void) {
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		channels = [NSMutableDictionary new];
		channelsLock = [NSLock new];
	});
}

static BettyChannel *channelFor(long long identifier) {
	initializeChannels();
	[channelsLock lock];
	BettyChannel *record = [[channels objectForKey:@(identifier)] retain];
	[channelsLock unlock];
	return [record autorelease];
}

// add registers record once its channel opened, or detaches it from a
// channel that failed to, and returns the channel's ID or 0.
static long long add(BettyChannel *record, id<BettyOpenChannel> channel, IOReturn result, int *error) {
	if (result != kIOReturnSuccess) {
		// The channel may outlive this failure; it must not call back into
		// a freed record.
		[channel setDelegate:nil];
		*error = result;
		return 0;
	}
	record.channel = channel;
	[channelsLock lock];
	long long identifier = nextID++;
	[channels setObject:record forKey:@(identifier)];
	[channelsLock unlock];
	*error = 0;
	return identifier;
}

static IOBluetoothDevice *deviceAt(const char *address, int *error) {
	IOBluetoothDevice *device = [IOBluetoothDevice deviceWithAddressString:[NSString stringWithUTF8String:address]];
	if (!device) {
		*error = kIOReturnBadArgument;
	}
	return device;
}

long long betty_channel_open_l2cap(const char *address, unsigned short psm, int *error) {
	@autoreleasepool {
		initializeChannels();
		IOBluetoothDevice *device = deviceAt(address, error);
		if (!device) {
			return 0;
		}
		BettyChannel *record = [[BettyChannel new] autorelease];
		IOBluetoothL2CAPChannel *channel = nil;
		IOReturn result = [device openL2CAPChannelSync:&channel withPSM:psm delegate:record];
		return add(record, (id<BettyOpenChannel>)channel, result, error);
	}
}

long long betty_channel_open_rfcomm(const char *address, const char *serviceUUID, int *error) {
	@autoreleasepool {
		initializeChannels();
		IOBluetoothDevice *device = deviceAt(address, error);
		if (!device) {
			return 0;
		}
		NSUUID *parsed = [[NSUUID alloc] initWithUUIDString:[NSString stringWithUTF8String:serviceUUID]];
		if (!parsed) {
			*error = kIOReturnBadArgument;
			return 0;
		}
		uuid_t bytes;
		[parsed getUUIDBytes:bytes];
		[parsed release];
		IOBluetoothSDPUUID *uuid = [IOBluetoothSDPUUID uuidWithBytes:bytes length:sizeof(bytes)];
		IOBluetoothSDPServiceRecord *service = [device getServiceRecordForUUID:uuid];
		if (!service) {
			IOReturn query = [device performSDPQuery:nil];
			if (query != kIOReturnSuccess) {
				*error = query;
				return 0;
			}
			service = [device getServiceRecordForUUID:uuid];
		}
		BluetoothRFCOMMChannelID channelID = 0;
		if (!service || [service getRFCOMMChannelID:&channelID] != kIOReturnSuccess || channelID == 0) {
			*error = kIOReturnNotFound;
			return 0;
		}
		BettyChannel *record = [[BettyChannel new] autorelease];
		IOBluetoothRFCOMMChannel *channel = nil;
		IOReturn result = [device openRFCOMMChannelSync:&channel withChannelID:channelID delegate:record];
		return add(record, (id<BettyOpenChannel>)channel, result, error);
	}
}

int betty_channel_read(long long identifier, void *output, int maximum, int timeout_ms, int *error) {
	@autoreleasepool {
		BettyChannel *record = channelFor(identifier);
		if (!record) {
			*error = kIOReturnNotFound;
			return 0;
		}
		[record.condition lock];
		if (record.buffer.length == 0 && !record.closed) {
			[record.condition waitUntilDate:[NSDate dateWithTimeIntervalSinceNow:(double)timeout_ms / 1000.0]];
		}
		if (record.buffer.length == 0) {
			BOOL closed = record.closed;
			[record.condition unlock];
			*error = closed ? kIOReturnNotOpen : 0;
			return 0;
		}
		NSUInteger count = MIN((NSUInteger)maximum, record.buffer.length);
		memcpy(output, record.buffer.bytes, count);
		[record.buffer replaceBytesInRange:NSMakeRange(0, count) withBytes:NULL length:0];
		[record.condition unlock];
		*error = 0;
		return (int)count;
	}
}

int betty_channel_write(long long identifier, void *data, int length) {
	@autoreleasepool {
		BettyChannel *record = channelFor(identifier);
		if (!record) {
			return kIOReturnNotFound;
		}
		if (length < 0 || length > UINT16_MAX) {
			return kIOReturnBadArgument;
		}
		return (int)[record.channel writeSync:data length:(UInt16)length];
	}
}

int betty_channel_close(long long identifier) {
	@autoreleasepool {
		initializeChannels();
		[channelsLock lock];
		BettyChannel *record = [[channels objectForKey:@(identifier)] retain];
		[channels removeObjectForKey:@(identifier)];
		[channelsLock unlock];
		if (!record) {
			return kIOReturnNotFound;
		}
		IOReturn result = [record.channel closeChannel];
		// IOBluetooth doesn't retain its delegate, and the channel can
		// outlive the record: detach it before the record goes, then wake
		// any read still waiting, which no closed callback will do now.
		[record.channel setDelegate:nil];
		[record markClosed];
		[record release];
		return (int)result;
	}
}
