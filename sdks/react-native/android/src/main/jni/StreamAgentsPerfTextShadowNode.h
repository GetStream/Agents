#pragma once

#include "StreamAgentsPerfTextMeasurementManager.h"

#include <react/renderer/components/StreamAgentsSpec/EventEmitters.h>
#include <react/renderer/components/StreamAgentsSpec/Props.h>
#include <react/renderer/components/view/ConcreteViewShadowNode.h>

namespace facebook::react {

extern const char StreamAgentsPerfTextComponentName[];

class StreamAgentsPerfTextShadowNode final : public ConcreteViewShadowNode<
  StreamAgentsPerfTextComponentName,
  StreamAgentsPerfTextProps,
  StreamAgentsPerfTextEventEmitter> {
 public:
  using ConcreteViewShadowNode::ConcreteViewShadowNode;

  static ShadowNodeTraits BaseTraits() {
    auto traits = ConcreteViewShadowNode::BaseTraits();
    traits.set(ShadowNodeTraits::Trait::LeafYogaNode);
    traits.set(ShadowNodeTraits::Trait::MeasurableYogaNode);
    return traits;
  }

  void setMeasurementManager(
    const std::shared_ptr<StreamAgentsPerfTextMeasurementManager> &mm);

  Size measureContent(
    const LayoutContext &layoutContext,
    const LayoutConstraints &layoutConstraints) const override;

 private:
  std::shared_ptr<StreamAgentsPerfTextMeasurementManager> measurementManager_;
};

} // namespace facebook::react
