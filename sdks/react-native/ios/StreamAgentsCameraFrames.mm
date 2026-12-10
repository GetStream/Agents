#import "StreamAgentsCameraFrames.h"

#ifdef RCT_NEW_ARCH_ENABLED

#import <CoreImage/CoreImage.h>
#import <ImageIO/ImageIO.h>
#import <React/RCTBridgeModule.h>
#import <WebRTC/WebRTC.h>
#import <atomic>

#if __has_include(<stream_react_native_webrtc/WebRTCModule.h>)
#import <stream_react_native_webrtc/WebRTCModule.h>
#else
#import "WebRTCModule.h"
#endif

static NSString *const StreamAgentsCameraFramesOnFrameEventName = @"StreamAgentsCameraFramesOnFrame";

/** A frame held for the agent: its picture, and its JPEG once it has been asked for. */
@interface StreamAgentsHeldFrame : NSObject
@property(nonatomic) double frameId;
@property(nonatomic) CVPixelBufferRef pixels;
@property(nonatomic, copy, nullable) NSString *jpeg;
@end

@implementation StreamAgentsHeldFrame
- (void)setPixels:(CVPixelBufferRef)pixels
{
  if (pixels != _pixels) {
    CVPixelBufferRetain(pixels);
    CVPixelBufferRelease(_pixels);
    _pixels = pixels;
  }
}
- (void)dealloc
{
  CVPixelBufferRelease(_pixels);
}
@end

/**
 * Reads the frames a local video track publishes and holds one every `every` milliseconds,
 * upright and at most `longestSide` pixels on its longest side, the newest `keep` of them. `kept`
 * hears of each with its id and the moment it counts as taken; `jpeg:done:` encodes a held one as
 * a JPEG of `quality` only when it is asked for.
 *
 * It watches the track as a renderer does rather than joining its video effects, so Stream
 * Video's own, such as a background blur, stay as the app set them; what is sampled is what the
 * call publishes, blurred or not. A frame due while the last is still being copied is skipped
 * rather than waited for. The held pictures are only touched on `queue`, and the oldest one's
 * pixel buffer is reused for the next.
 */
@interface StreamAgentsCameraFramesRenderer : NSObject <RTCVideoRenderer>
- (instancetype)initWithTrack:(RTCVideoTrack *)track
                        every:(double)every
                  longestSide:(CGFloat)longestSide
                      quality:(CGFloat)quality
                         keep:(NSUInteger)keep
                      context:(CIContext *)context
                        queue:(dispatch_queue_t)queue
                         kept:(void (^)(double frameId, double capturedAt))kept;
- (void)attach;
- (void)detach;
- (void)jpeg:(double)frameId done:(void (^)(NSString *_Nullable jpeg))done;
@end

@implementation StreamAgentsCameraFramesRenderer {
  RTCVideoTrack *_track;
  double _every;
  CGFloat _longestSide;
  CGFloat _quality;
  NSUInteger _keep;
  CIContext *_context;
  dispatch_queue_t _queue;
  void (^_kept)(double, double);
  std::atomic<bool> _copying;
  std::atomic<bool> _detached;
  double _lastKept;
  double _counter;
  NSMutableArray<StreamAgentsHeldFrame *> *_held;
}

- (instancetype)initWithTrack:(RTCVideoTrack *)track
                        every:(double)every
                  longestSide:(CGFloat)longestSide
                      quality:(CGFloat)quality
                         keep:(NSUInteger)keep
                      context:(CIContext *)context
                        queue:(dispatch_queue_t)queue
                         kept:(void (^)(double, double))kept
{
  if (self = [super init]) {
    _track = track;
    _every = every;
    _longestSide = longestSide;
    _quality = quality;
    _keep = MAX(keep, (NSUInteger)1);
    _context = context;
    _queue = queue;
    _kept = [kept copy];
    _copying = false;
    _detached = false;
    _lastKept = 0;
    _counter = 0;
    _held = [NSMutableArray array];
  }
  return self;
}

- (void)attach
{
  [_track addRenderer:self];
}

- (void)detach
{
  _detached = true;
  [_track removeRenderer:self];
  dispatch_async(_queue, ^{
    [self->_held removeAllObjects];
  });
}

- (void)setSize:(CGSize)size
{
}

- (void)renderFrame:(nullable RTCVideoFrame *)frame
{
  bool idle = false;
  if (frame == nil || _detached || !_copying.compare_exchange_strong(idle, true)) {
    return;
  }
  double now = [[NSDate date] timeIntervalSince1970] * 1000;
  if (now - _lastKept < _every) {
    _copying = false;
    return;
  }
  _lastKept = now;
  CIImage *image = [self uprightImageOf:frame];
  if (image == nil) {
    _copying = false;
    return;
  }
  dispatch_async(_queue, ^{
    [self hold:image at:now];
    self->_copying = false;
  });
}

/** Draws `image` scaled down into a held pixel buffer, reusing the oldest one's when it fits. */
- (void)hold:(CIImage *)image at:(double)capturedAt
{
  if (_detached) {
    return;
  }
  CGFloat longest = MAX(image.extent.size.width, image.extent.size.height);
  if (longest <= 0) {
    return;
  }
  CGFloat scale = MIN(1, _longestSide / longest);
  CIImage *scaled = [image imageByApplyingTransform:CGAffineTransformMakeScale(scale, scale)];
  scaled = [scaled imageByApplyingTransform:CGAffineTransformMakeTranslation(-scaled.extent.origin.x, -scaled.extent.origin.y)];
  size_t width = ((size_t)floor(scaled.extent.size.width)) & ~(size_t)1;
  size_t height = ((size_t)floor(scaled.extent.size.height)) & ~(size_t)1;
  if (width < 2 || height < 2) {
    return;
  }

  StreamAgentsHeldFrame *held = nil;
  if (_held.count >= _keep) {
    held = _held.firstObject;
    [_held removeObjectAtIndex:0];
  }
  CVPixelBufferRef pixels = held.pixels;
  if (pixels == NULL || CVPixelBufferGetWidth(pixels) != width || CVPixelBufferGetHeight(pixels) != height) {
    pixels = [self pixelBufferOfWidth:width height:height];
    if (pixels == NULL) {
      return;
    }
    held = held ?: [StreamAgentsHeldFrame new];
    held.pixels = pixels;
    CVPixelBufferRelease(pixels);
  }
  [_context render:scaled toCVPixelBuffer:held.pixels];
  _counter += 1;
  held.frameId = _counter;
  held.jpeg = nil;
  [_held addObject:held];
  _kept(_counter, capturedAt);
}

/** A bi-planar 4:2:0 pixel buffer, tagged so Core Image reads back the colors it wrote. */
- (CVPixelBufferRef)pixelBufferOfWidth:(size_t)width height:(size_t)height
{
  CVPixelBufferRef pixels = NULL;
  NSDictionary *attributes = @{(id)kCVPixelBufferIOSurfacePropertiesKey : @{}};
  if (CVPixelBufferCreate(kCFAllocatorDefault, width, height, kCVPixelFormatType_420YpCbCr8BiPlanarFullRange,
                          (__bridge CFDictionaryRef)attributes, &pixels) != kCVReturnSuccess) {
    return NULL;
  }
  CVBufferSetAttachment(pixels, kCVImageBufferYCbCrMatrixKey, kCVImageBufferYCbCrMatrix_ITU_R_709_2, kCVAttachmentMode_ShouldPropagate);
  CVBufferSetAttachment(pixels, kCVImageBufferColorPrimariesKey, kCVImageBufferColorPrimaries_ITU_R_709_2, kCVAttachmentMode_ShouldPropagate);
  CVBufferSetAttachment(pixels, kCVImageBufferTransferFunctionKey, kCVImageBufferTransferFunction_ITU_R_709_2, kCVAttachmentMode_ShouldPropagate);
  return pixels;
}

- (void)jpeg:(double)frameId done:(void (^)(NSString *_Nullable))done
{
  dispatch_async(_queue, ^{
    StreamAgentsHeldFrame *frame = nil;
    for (StreamAgentsHeldFrame *each in self->_held) {
      if (each.frameId == frameId) {
        frame = each;
        break;
      }
    }
    if (frame == nil || self->_detached) {
      done(nil);
      return;
    }
    if (frame.jpeg == nil) {
      CIImage *image = [CIImage imageWithCVPixelBuffer:frame.pixels];
      CGColorSpaceRef colorSpace = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
      NSData *jpeg = [self->_context JPEGRepresentationOfImage:image
                                                    colorSpace:colorSpace
                                                       options:@{(id)kCGImageDestinationLossyCompressionQuality : @(self->_quality)}];
      CGColorSpaceRelease(colorSpace);
      frame.jpeg = [jpeg base64EncodedStringWithOptions:0];
    }
    done(frame.jpeg);
  });
}

/** The frame's picture turned upright, or nil when it can't be read. */
- (nullable CIImage *)uprightImageOf:(RTCVideoFrame *)frame
{
  CIImage *image = [self imageOf:frame.buffer];
  if (image == nil) {
    return nil;
  }
  switch (frame.rotation) {
    case RTCVideoRotation_90:
      return [image imageByApplyingCGOrientation:kCGImagePropertyOrientationRight];
    case RTCVideoRotation_180:
      return [image imageByApplyingCGOrientation:kCGImagePropertyOrientationDown];
    case RTCVideoRotation_270:
      return [image imageByApplyingCGOrientation:kCGImagePropertyOrientationLeft];
    default:
      return image;
  }
}

/**
 * The buffer's picture. A camera's own pixel buffer is read as it is; any other buffer, such as
 * the NV12 one a processed track carries, is copied into a new pixel buffer first.
 */
- (nullable CIImage *)imageOf:(id<RTCVideoFrameBuffer>)buffer
{
  if ([buffer isKindOfClass:[RTCCVPixelBuffer class]]) {
    RTCCVPixelBuffer *camera = (RTCCVPixelBuffer *)buffer;
    CIImage *image = [CIImage imageWithCVPixelBuffer:camera.pixelBuffer];
    if (![camera requiresCropping]) {
      return image;
    }
    // Core Image counts rows from the bottom, the buffer's crop from the top.
    size_t height = CVPixelBufferGetHeight(camera.pixelBuffer);
    CGRect crop = CGRectMake(camera.cropX, height - camera.cropY - camera.cropHeight, camera.cropWidth, camera.cropHeight);
    return [image imageByCroppingToRect:crop];
  }
  id<RTCI420Buffer> i420 = [buffer toI420];
  if (i420 == nil || i420.width <= 0 || i420.height <= 0) {
    return nil;
  }
  CVPixelBufferRef pixels = NULL;
  NSDictionary *attributes = @{(id)kCVPixelBufferIOSurfacePropertiesKey : @{}};
  if (CVPixelBufferCreate(kCFAllocatorDefault, i420.width, i420.height, kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange,
                          (__bridge CFDictionaryRef)attributes, &pixels) != kCVReturnSuccess) {
    return nil;
  }
  CVPixelBufferLockBaseAddress(pixels, 0);
  uint8_t *y = (uint8_t *)CVPixelBufferGetBaseAddressOfPlane(pixels, 0);
  size_t yStride = CVPixelBufferGetBytesPerRowOfPlane(pixels, 0);
  for (int row = 0; row < i420.height; row++) {
    memcpy(y + row * yStride, i420.dataY + row * i420.strideY, i420.width);
  }
  uint8_t *uv = (uint8_t *)CVPixelBufferGetBaseAddressOfPlane(pixels, 1);
  size_t uvStride = CVPixelBufferGetBytesPerRowOfPlane(pixels, 1);
  for (int row = 0; row < i420.chromaHeight; row++) {
    const uint8_t *u = i420.dataU + row * i420.strideU;
    const uint8_t *v = i420.dataV + row * i420.strideV;
    uint8_t *line = uv + row * uvStride;
    for (int column = 0; column < i420.chromaWidth; column++) {
      line[2 * column] = u[column];
      line[2 * column + 1] = v[column];
    }
  }
  CVPixelBufferUnlockBaseAddress(pixels, 0);
  CIImage *image = [CIImage imageWithCVPixelBuffer:pixels];
  CVPixelBufferRelease(pixels);
  return image;
}

@end

@implementation StreamAgentsCameraFrames {
  NSMutableDictionary<NSString *, StreamAgentsCameraFramesRenderer *> *_renderers;
  CIContext *_context;
  dispatch_queue_t _queue;
}

// Registered here rather than through `codegenConfig.ios.modulesProvider`: the provider list is
// resolved at startup and reports a missing class as an error, while this module is only compiled
// in when the app has Stream Video's WebRTC.
RCT_EXPORT_MODULE(StreamAgentsCameraFrames)

+ (BOOL)requiresMainQueueSetup
{
  return NO;
}

- (instancetype)init
{
  if (self = [super init]) {
    _renderers = [NSMutableDictionary dictionary];
    _context = [CIContext context];
    _queue = dispatch_queue_create("io.getstream.agents.camera-frames", DISPATCH_QUEUE_SERIAL);
  }
  return self;
}

- (NSArray<NSString *> *)supportedEvents
{
  return @[ StreamAgentsCameraFramesOnFrameEventName ];
}

- (std::shared_ptr<facebook::react::TurboModule>)getTurboModule:
    (const facebook::react::ObjCTurboModule::InitParams &)params
{
  return std::make_shared<facebook::react::NativeStreamAgentsCameraFramesSpecJSI>(params);
}

- (WebRTCModule *)webrtc
{
  id module = [self.moduleRegistry moduleForName:"WebRTCModule"];
  return [module isKindOfClass:[WebRTCModule class]] ? module : nil;
}

- (void)start:(NSString *)trackId
         every:(double)every
   longestSide:(double)longestSide
       quality:(double)quality
          keep:(double)keep
{
  WebRTCModule *webrtc = [self webrtc];
  if (webrtc == nil) {
    return;
  }
  __weak StreamAgentsCameraFrames *weakSelf = self;
  // Tracks are created and disposed on WebRTC's own queue, so they are looked up there too.
  dispatch_async(webrtc.workerQueue, ^{
    StreamAgentsCameraFrames *strongSelf = weakSelf;
    RTCMediaStreamTrack *track = [webrtc trackForId:trackId];
    if (strongSelf == nil || ![track isKindOfClass:[RTCVideoTrack class]]) {
      return;
    }
    StreamAgentsCameraFramesRenderer *renderer =
        [[StreamAgentsCameraFramesRenderer alloc] initWithTrack:(RTCVideoTrack *)track
                                                          every:every
                                                    longestSide:longestSide
                                                        quality:quality
                                                           keep:(NSUInteger)keep
                                                        context:strongSelf->_context
                                                          queue:strongSelf->_queue
                                                           kept:^(double frameId, double capturedAt) {
                                                             [weakSelf sendEventWithName:StreamAgentsCameraFramesOnFrameEventName
                                                                                    body:@{
                                                                                      @"trackId" : trackId,
                                                                                      @"frameId" : @(frameId),
                                                                                      @"capturedAt" : @(capturedAt),
                                                                                    }];
                                                           }];
    StreamAgentsCameraFramesRenderer *previous;
    @synchronized(strongSelf->_renderers) {
      previous = strongSelf->_renderers[trackId];
      strongSelf->_renderers[trackId] = renderer;
    }
    [previous detach];
    [renderer attach];
  });
}

- (void)stop:(NSString *)trackId
{
  WebRTCModule *webrtc = [self webrtc];
  StreamAgentsCameraFramesRenderer *renderer;
  @synchronized(_renderers) {
    renderer = _renderers[trackId];
    [_renderers removeObjectForKey:trackId];
  }
  if (renderer == nil) {
    return;
  }
  if (webrtc != nil) {
    dispatch_async(webrtc.workerQueue, ^{
      [renderer detach];
    });
  } else {
    [renderer detach];
  }
}

- (void)jpeg:(NSString *)trackId
     frameId:(double)frameId
     resolve:(RCTPromiseResolveBlock)resolve
      reject:(RCTPromiseRejectBlock)reject
{
  StreamAgentsCameraFramesRenderer *renderer;
  @synchronized(_renderers) {
    renderer = _renderers[trackId];
  }
  if (renderer == nil) {
    reject(@"E_FRAME_GONE", [NSString stringWithFormat:@"the camera track %@ is not sampled", trackId], nil);
    return;
  }
  [renderer jpeg:frameId
            done:^(NSString *jpeg) {
              if (jpeg != nil) {
                resolve(jpeg);
              } else {
                reject(@"E_FRAME_GONE", [NSString stringWithFormat:@"frame %.0f is no longer held", frameId], nil);
              }
            }];
}

- (void)invalidate
{
  NSArray<StreamAgentsCameraFramesRenderer *> *all;
  @synchronized(_renderers) {
    all = _renderers.allValues;
    [_renderers removeAllObjects];
  }
  for (StreamAgentsCameraFramesRenderer *renderer in all) {
    [renderer detach];
  }
  [super invalidate];
}

@end

#endif
