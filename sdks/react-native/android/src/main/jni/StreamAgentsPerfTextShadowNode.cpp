#include "StreamAgentsPerfTextShadowNode.h"

namespace facebook::react {

extern const char StreamAgentsPerfTextComponentName[] = "StreamAgentsPerfText";

void StreamAgentsPerfTextShadowNode::setMeasurementManager(
  const std::shared_ptr<StreamAgentsPerfTextMeasurementManager> &mm) {
  ensureUnsealed();
  measurementManager_ = mm;
}

Size StreamAgentsPerfTextShadowNode::measureContent(
  const LayoutContext &layoutContext,
  const LayoutConstraints &layoutConstraints) const {
  // Ask measurement manager, drilling props so it can size based on text, fontSize, etc.
  return measurementManager_->measure(getSurfaceId(), layoutConstraints, getConcreteProps());
}

} // namespace facebook::react
