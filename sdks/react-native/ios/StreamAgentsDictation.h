#ifdef RCT_NEW_ARCH_ENABLED

#import <React/RCTEventEmitter.h>

#if __has_include(<StreamAgentsSpec/StreamAgentsSpec.h>)
#import <StreamAgentsSpec/StreamAgentsSpec.h>
#elif __has_include("StreamAgentsSpec.h")
#import "StreamAgentsSpec.h"
#else
#error "Unable to find generated codegen spec header for StreamAgentsDictation."
#endif

// Speech-to-text for the composer's dictation button. The implementation lives in
// StreamAgentsDictationModule.swift. These files are only compiled when dictation is enabled
// (`$StreamAgentsEnableDictation = true` in the Podfile, or the package's Expo config plugin), since
// referencing the Speech framework requires apps to declare a speech recognition usage description.
@interface StreamAgentsDictation : RCTEventEmitter <NativeStreamAgentsDictationSpec>
@end

#endif
