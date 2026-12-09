#import "StreamAgentsDictation.h"

#ifdef RCT_NEW_ARCH_ENABLED

#if __has_include(<stream_agents_react_native/stream_agents_react_native-Swift.h>)
#import <stream_agents_react_native/stream_agents_react_native-Swift.h>
#elif __has_include("stream_agents_react_native-Swift.h")
#import "stream_agents_react_native-Swift.h"
#else
#error "Unable to import generated Swift header for StreamAgentsDictation."
#endif

static NSString *const StreamAgentsDictationOnStateEventName = @"StreamAgentsDictationOnState";
static NSString *const StreamAgentsDictationOnResultEventName = @"StreamAgentsDictationOnResult";
static NSString *const StreamAgentsDictationOnErrorEventName = @"StreamAgentsDictationOnError";
static NSString *const StreamAgentsDictationOnLevelEventName = @"StreamAgentsDictationOnLevel";

@interface StreamAgentsDictation () <StreamAgentsDictationEventSink>
@end

@implementation StreamAgentsDictation {
  StreamAgentsDictationModule *moduleInstance;
}

// Registered here rather than through `codegenConfig.ios.modulesProvider`: the provider list is
// resolved at startup and reports a missing class as an error, while this module is only compiled
// in when dictation is enabled.
RCT_EXPORT_MODULE(StreamAgentsDictation)

+ (BOOL)requiresMainQueueSetup
{
  return NO;
}

- (instancetype)init
{
  if (self = [super init]) {
    moduleInstance = [StreamAgentsDictationModule new];
    moduleInstance.eventSink = self;
  }
  return self;
}

- (NSArray<NSString *> *)supportedEvents
{
  return @[
    StreamAgentsDictationOnStateEventName,
    StreamAgentsDictationOnResultEventName,
    StreamAgentsDictationOnErrorEventName,
    StreamAgentsDictationOnLevelEventName,
  ];
}

- (std::shared_ptr<facebook::react::TurboModule>)getTurboModule:
    (const facebook::react::ObjCTurboModule::InitParams &)params
{
  return std::make_shared<facebook::react::NativeStreamAgentsDictationSpecJSI>(params);
}

- (void)start:(JS::NativeStreamAgentsDictation::DictationStartOptions &)options
{
  NSMutableDictionary *dict = [NSMutableDictionary dictionary];

  auto interimOpt = options.interimResults();
  if (interimOpt.has_value()) {
    dict[@"interimResults"] = @(*interimOpt);
  }

  auto langOpt = options.language();
  if (langOpt && langOpt != (id)kCFNull) {
    dict[@"language"] = langOpt;
  }

  auto silenceOpt = options.silenceTimeoutMs();
  if (silenceOpt.has_value()) {
    dict[@"silenceTimeoutMs"] = @(*silenceOpt);
  }

  [moduleInstance startWithOptions:dict eventEmitter:self];
}

- (void)stop
{
  [moduleInstance stop];
}

- (void)cancel
{
  [moduleInstance cancel];
}

- (NSNumber *)isRecording
{
  return @([moduleInstance isRecording]);
}

#pragma mark - StreamAgentsDictationEventSink

- (void)emitOnState:(NSDictionary *)value
{
  [self sendEventWithName:StreamAgentsDictationOnStateEventName body:value];
}

- (void)emitOnResult:(NSDictionary *)value
{
  [self sendEventWithName:StreamAgentsDictationOnResultEventName body:value];
}

- (void)emitOnError:(NSDictionary *)value
{
  [self sendEventWithName:StreamAgentsDictationOnErrorEventName body:value];
}

- (void)emitOnLevel:(NSDictionary *)value
{
  [self sendEventWithName:StreamAgentsDictationOnLevelEventName body:value];
}

@end

#endif
