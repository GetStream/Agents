package io.getstream.agents.reactnative;

import androidx.annotation.Nullable;
import com.facebook.react.TurboReactPackage;
import com.facebook.react.bridge.NativeModule;
import com.facebook.react.bridge.ReactApplicationContext;
import com.facebook.react.module.model.ReactModuleInfo;
import com.facebook.react.module.model.ReactModuleInfoProvider;
import com.facebook.react.uimanager.ViewManager;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

public class StreamAgentsPackage extends TurboReactPackage {
  private static final String DICTATION_MODULE = "StreamAgentsDictation";
  private static final String AGENT_MODULE = "StreamAgentsAgent";

  @Nullable
  @Override
  public NativeModule getModule(String name, ReactApplicationContext reactContext) {
    if (name.equals(DICTATION_MODULE)) {
      return createNewArchModule("io.getstream.agents.reactnative.StreamAgentsDictationModule", reactContext);
    }

    if (name.equals(AGENT_MODULE)) {
      return createNewArchModule("io.getstream.agents.reactnative.StreamAgentsAgentModule", reactContext);
    }

    return null;
  }

  @Override
  public ReactModuleInfoProvider getReactModuleInfoProvider() {
    return () -> {
      final Map<String, ReactModuleInfo> moduleInfos = new HashMap<>();
      moduleInfos.put(
              DICTATION_MODULE,
              new ReactModuleInfo(
                      DICTATION_MODULE,
                      DICTATION_MODULE,
                      false, // canOverrideExistingModule
                      false, // needsEagerInit
                      false, // hasConstants
                      false, // isCxxModule
                      true // isTurboModule
              ));
      moduleInfos.put(
              AGENT_MODULE,
              new ReactModuleInfo(
                      AGENT_MODULE,
                      AGENT_MODULE,
                      false, // canOverrideExistingModule
                      false, // needsEagerInit
                      false, // hasConstants
                      false, // isCxxModule
                      true // isTurboModule
              ));
      return moduleInfos;
    };
  }

  @Override
  public List<ViewManager> createViewManagers(ReactApplicationContext reactContext) {
    return Collections.<ViewManager>singletonList(new StreamAgentsPerfTextViewManager());
  }

  @Nullable
  private NativeModule createNewArchModule(
          String className,
          ReactApplicationContext reactContext
  ) {
    try {
      Class<?> moduleClass = Class.forName(className);
      return (NativeModule) moduleClass
              .getConstructor(ReactApplicationContext.class)
              .newInstance(reactContext);
    } catch (Throwable ignored) {
      return null;
    }
  }
}
