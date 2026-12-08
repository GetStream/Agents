#pragma once

#include "StreamAgentsPerfTextShadowNode.h"
#include "StreamAgentsPerfTextMeasurementManager.h"

#include <react/renderer/core/ConcreteComponentDescriptor.h>

namespace facebook::react {

class StreamAgentsPerfTextComponentDescriptor final
  : public ConcreteComponentDescriptor<StreamAgentsPerfTextShadowNode> {
 public:
  using ConcreteComponentDescriptor::ConcreteComponentDescriptor;
  StreamAgentsPerfTextComponentDescriptor(
    const ComponentDescriptorParameters &parameters)
      : ConcreteComponentDescriptor(parameters),
        measurementManager_(std::make_shared<StreamAgentsPerfTextMeasurementManager>(contextContainer_)) {}

  void adopt(ShadowNode &shadowNode) const override {
    ConcreteComponentDescriptor::adopt(shadowNode);
    auto &node = static_cast<StreamAgentsPerfTextShadowNode &>(shadowNode);
    node.setMeasurementManager(measurementManager_);
  }

 private:
  const std::shared_ptr<StreamAgentsPerfTextMeasurementManager> measurementManager_;
};

} // namespace facebook::react
