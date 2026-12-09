package io.getstream.agents.android.openui.library

import io.getstream.agents.android.openui.lang.OpenUIObject
import io.getstream.agents.android.openui.lang.OpenUIValue

/**
 * Defines a function of the app's that programs call as `@Name(...)`, with positional arguments
 * in the order of [params] (port of `defineFunction`).
 *
 * ```kotlin
 * val percent = defineFunction(
 *     name = "Percent",
 *     description = "Share of a total, in percent",
 *     params = listOf(PropField.required("part", PropType.number), PropField.required("total", PropType.number)),
 *     returns = PropType.number,
 * ) { args -> OpenUIValue.Num(args["part"].numberValue!! / args["total"].numberValue!! * 100) }
 * ```
 *
 * Arguments are checked against [params], and the result against [returns]. A call with invalid
 * arguments, or whose [fn] throws, evaluates to null and reports a runtime error.
 *
 * @param fn Runs the function with its arguments by name, schema defaults applied.
 */
internal fun defineFunction(
    name: String,
    description: String,
    params: List<PropField>,
    returns: PropType? = null,
    fn: (OpenUIObject) -> OpenUIValue,
): DefinedFunction = DefinedFunction(name, description, params, returns, fn)

/**
 * A function of the app's, called as `@Name(...)` in programs (port of `DefinedFunction`); create
 * one with [defineFunction].
 */
internal class DefinedFunction internal constructor(
    /** The name programs call it by. */
    val name: String,
    /** What it does, for the prompt. */
    val description: String,
    /** Its positional parameters. */
    val params: List<PropField>,
    /** Its result type, checked at runtime and shown in the prompt. */
    val returns: PropType? = null,
    /** Runs the function with its arguments by name. */
    val fn: (OpenUIObject) -> OpenUIValue,
) {
    internal val paramsSchema: OpenUIValue get() = PropField.objectSchema(params, description = null)

    /** The prompt signature: `Percent(part: number, total: number) → number`. */
    internal val signature: String
        get() {
            val base = params.joinToString(", ", "$name(", ")") { it.signature }
            return returns?.let { "$base → ${it.signature}" } ?: base
        }
}

/**
 * Defines an action step of the app's, used like the built-in steps:
 * `Button("Copy", @CopyToClipboard(id))` or inside `Action([...])` (port of `defineAction`).
 *
 * On click it reaches the action handler as an action event whose `type` is the action's name and
 * whose `params` are its arguments. A step with invalid arguments does nothing.
 */
internal fun defineAction(name: String, description: String, params: List<PropField>): DefinedAction =
    DefinedAction(name, description, params)

/** An action step of the app's (port of `DefinedAction`); create one with [defineAction]. */
internal data class DefinedAction internal constructor(
    /** The name programs use it by, and the `type` of its action events. */
    val name: String,
    /** What it does, for the prompt. */
    val description: String,
    /** Its positional parameters, the `params` of its action events. */
    val params: List<PropField>,
) {
    internal val paramsSchema: OpenUIValue get() = PropField.objectSchema(params, description = null)

    /** The prompt signature: `CopyToClipboard(text: string)`. */
    internal val signature: String get() = params.joinToString(", ", "$name(", ")") { it.signature }

    /**
     * The JSON shape of a step of this action, the `$defs` entry a slot that takes only some
     * actions refers to: `{type: "CopyToClipboard", params: {...}}`.
     */
    internal val stepSchema: OpenUIValue
        get() = PropField.objectSchema(
            listOf(
                PropField.required("type", PropType.literal(name)),
                PropField.required("params", PropType.objectOf(params)),
            ),
            description = null,
        )
}
