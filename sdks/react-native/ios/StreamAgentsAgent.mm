#import "StreamAgentsAgent.h"

#ifdef RCT_NEW_ARCH_ENABLED

#import "StreamAgentsAgentAPI.h"

// Implemented in StreamAgentsAgentModule.swift.
@interface StreamAgentsAgentModule : NSObject <StreamAgentsAgentModuleAPI>
@end

@implementation StreamAgentsAgent {
  StreamAgentsAgentModule *moduleInstance;
}

RCT_EXPORT_MODULE(StreamAgentsAgent)

+ (BOOL)requiresMainQueueSetup
{
  return NO;
}

- (instancetype)init
{
  if (self = [super init]) {
    moduleInstance = [StreamAgentsAgentModule new];
  }
  return self;
}

- (NSString *)installId
{
  return [StreamAgentsAgentModule installId];
}

- (void)openAuthSession:(NSString *)url
         callbackScheme:(NSString *)callbackScheme
                resolve:(RCTPromiseResolveBlock)resolve
                 reject:(RCTPromiseRejectBlock)reject
{
  [moduleInstance openAuthSessionWithUrl:url
                          callbackScheme:callbackScheme
                              completion:^(NSString *_Nullable callback, NSString *_Nullable error) {
                                if (error) {
                                  reject(@"stream_agents_auth_session", error, nil);
                                } else {
                                  resolve(callback ?: @"");
                                }
                              }];
}

- (std::shared_ptr<facebook::react::TurboModule>)getTurboModule:
    (const facebook::react::ObjCTurboModule::InitParams &)params
{
  return std::make_shared<facebook::react::NativeStreamAgentsAgentSpecJSI>(params);
}

@end

#endif
