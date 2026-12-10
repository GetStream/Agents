#import <Foundation/Foundation.h>

NS_ASSUME_NONNULL_BEGIN

/// Receives dictation events from `StreamAgentsDictationModule` (Swift). `StreamAgentsDictation.mm`
/// implements it and forwards the events to JavaScript.
@protocol StreamAgentsDictationEventSink <NSObject>

- (void)emitOnState:(NSDictionary *)value NS_SWIFT_NAME(emitOnState(_:));
- (void)emitOnResult:(NSDictionary *)value NS_SWIFT_NAME(emitOnResult(_:));
- (void)emitOnError:(NSDictionary *)value NS_SWIFT_NAME(emitOnError(_:));
- (void)emitOnLevel:(NSDictionary *)value NS_SWIFT_NAME(emitOnLevel(_:));

@end

/// What `StreamAgentsDictation.mm` calls on `StreamAgentsDictationModule` (Swift), which conforms to it.
@protocol StreamAgentsDictationModuleAPI <NSObject>

@property (nonatomic, weak, nullable) id<StreamAgentsDictationEventSink> eventSink;

- (void)startWithOptions:(nullable NSDictionary *)options
            eventEmitter:(NSObject *)eventEmitter
    NS_SWIFT_NAME(startWithOptions(_:eventEmitter:));
- (void)stop;
- (void)cancel;
- (BOOL)isRecording;

@end

NS_ASSUME_NONNULL_END
