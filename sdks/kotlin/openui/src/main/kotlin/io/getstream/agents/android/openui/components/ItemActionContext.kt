package io.getstream.agents.android.openui.components

import io.getstream.agents.android.openui.lang.ActionStepType
import io.getstream.agents.android.openui.lang.BuiltinActionType
import io.getstream.agents.android.openui.lang.JS
import io.getstream.agents.android.openui.lang.OpenUIJson
import io.getstream.agents.android.openui.lang.OpenUIObject
import io.getstream.agents.android.openui.lang.OpenUIValue
import io.getstream.agents.android.openui.lang.arrayValue
import io.getstream.agents.android.openui.lang.get
import io.getstream.agents.android.openui.lang.objectValue
import io.getstream.agents.android.openui.lang.stringValue

/** Merges a clicked item's details into a card block's shared action (port of `withItemContext`). */
internal object ItemActionContext {

    fun merge(action: OpenUIValue?, item: OpenUIObject): OpenUIValue {
        if (action == null || action is OpenUIValue.Null) {
            return OpenUIValue.obj(
                "type" to OpenUIValue.Str(BuiltinActionType.CONTINUE_CONVERSATION),
                "params" to OpenUIValue.Obj(item),
            )
        }
        val steps = action["steps"].arrayValue
        if (steps != null) {
            val plan = action.objectValue
            if (item.isEmpty() || plan == null) return action
            val suffix = "Selected item: " + OpenUIJson.stringify(OpenUIValue.Obj(item))
            val merged = steps.map { step ->
                val fields = step.objectValue
                if (step["type"] != OpenUIValue.Str(ActionStepType.CONTINUE_CONVERSATION) || fields == null) {
                    step
                } else {
                    val existing = fields["context"].stringValue
                    OpenUIValue.Obj(
                        fields.with(
                            "context",
                            OpenUIValue.Str(if (existing.isNullOrEmpty()) suffix else "$existing\n$suffix"),
                        ),
                    )
                }
            }
            return OpenUIValue.Obj(plan.with("steps", OpenUIValue.Arr(merged)))
        }
        val params = OpenUIObject.build {
            action["params"].objectValue?.forEach { (key, value) -> this[key] = value }
            action["url"]?.let { this["url"] = it }
            action["context"]?.takeIf(JS::isTruthy)?.let { this["context"] = it }
            item.forEach { (key, value) -> this[key] = value }
        }
        val type = action["type"]?.let(JS::toString) ?: BuiltinActionType.CONTINUE_CONVERSATION
        return OpenUIValue.obj("type" to OpenUIValue.Str(type), "params" to OpenUIValue.Obj(params))
    }

    /** An item context object without the absent values. */
    fun obj(vararg pairs: Pair<String, OpenUIValue?>): OpenUIObject = OpenUIObject.of(*pairs)
}
