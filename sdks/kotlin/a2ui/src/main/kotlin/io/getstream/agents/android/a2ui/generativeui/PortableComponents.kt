package io.getstream.agents.android.a2ui.generativeui

import io.getstream.agents.android.a2ui.core.A2UIIdentifier
import io.getstream.agents.android.a2ui.core.A2UIJson
import io.getstream.agents.android.a2ui.core.A2UIProtocol
import io.getstream.agents.android.a2ui.core.Catalog
import io.getstream.agents.android.a2ui.core.ComponentDefinition
import io.getstream.agents.android.ui.AIUIComponent
import io.getstream.agents.android.ui.AIUIComponentDefinition
import java.util.Locale

/**
 * The app's components, described once for every platform and the agent, as A2UI components: a
 * component's parameters are its properties, and what its events do joins its description, since
 * it reports them itself rather than through an `action` the agent writes.
 */
internal object PortableComponents {

    /** The A2UI type of a component, named as the basic catalog names its own: `place_card` is `PlaceCard`. */
    fun typeName(name: String): String = name.split('_', '-', ' ').filter { it.isNotEmpty() }.joinToString("") { part ->
        part.replaceFirstChar { it.titlecase(Locale.ROOT) }
    }

    /**
     * The catalog entry of [component], or `null` when its name or a parameter's isn't an A2UI
     * identifier, or a parameter is named `component`, the key that holds a component's type.
     */
    fun definition(component: AIUIComponent): ComponentDefinition? {
        val definition = component.definition
        val type = typeName(definition.name)
        if (!A2UIIdentifier.isValid(type) || type == A2UIProtocol.SURFACE_TYPE) return null
        val schema = definition.parametersSchema
        val properties = A2UIJson.map(schema["properties"]).orEmpty().mapNotNull { (key, value) ->
            A2UIJson.map(value)?.let { key to it }
        }.toMap()
        if (properties.keys.any { it == TYPE_KEY || !A2UIIdentifier.isValid(it) }) return null
        val notes = listOf(definition.description) + definition.events.map { it.description }
        return ComponentDefinition(
            name = type,
            description = notes.filter { it.isNotBlank() }.joinToString(" ") { sentence(it) },
            properties = properties,
            required = A2UIJson.list(schema["required"]).orEmpty().filterIsInstance<String>(),
        )
    }

    /**
     * The app's components the agent can place with [catalog], each with its A2UI definition. One
     * whose definition isn't valid, or whose type the catalog or an earlier component already has,
     * is left out.
     */
    fun placeable(components: List<AIUIComponent>, catalog: Catalog): List<Pair<AIUIComponent, ComponentDefinition>> {
        val taken = HashSet(catalog.components.keys)
        return components.mapNotNull { component ->
            val definition = definition(component) ?: return@mapNotNull null
            if (taken.add(definition.name)) component to definition else null
        }
    }

    /**
     * Whether [arguments] fit the parameters of [definition]: each required one is there, and each
     * one there has its parameter's type. While they don't, such as while they are still streaming
     * in, the component shows nothing.
     */
    fun fits(arguments: Map<String, Any?>, definition: AIUIComponentDefinition): Boolean =
        fitsObject(arguments, definition.parametersSchema)

    // Whether [value] has the JSON Schema type of [schema]. A type it doesn't know fits anything.
    private fun fits(value: Any?, schema: Map<*, *>): Boolean = when (schema["type"]) {
        "string" -> value is String && (schema["enum"] as? List<*>)?.any { it == value } != false &&
            (schema["format"] !in DATE_FORMATS || isDate(value))
        "number" -> value is Number && value.toDouble().isFinite()
        "integer" -> value is Number && value.toDouble().let { it.isFinite() && it % 1.0 == 0.0 }
        "boolean" -> value is Boolean
        "array" -> value is List<*> && value.all { item -> fits(item, A2UIJson.map(schema["items"]).orEmpty()) }
        "object" -> value is Map<*, *> && fitsObject(value, schema)
        else -> true
    }

    private fun fitsObject(value: Map<*, *>, schema: Map<*, *>): Boolean {
        val required = A2UIJson.list(schema["required"]).orEmpty().filterIsInstance<String>().toSet()
        return A2UIJson.map(schema["properties"]).orEmpty().all { (name, property) ->
            val item = value[name] ?: return@all name !in required
            fits(item, A2UIJson.map(property).orEmpty())
        }
    }

    private const val TYPE_KEY = "component"

    // The formats whose strings are dates.
    private val DATE_FORMATS = setOf("date", "date-time")

    private val RFC_3339 =
        Regex("""(\d{4})-(\d{2})-(\d{2})[Tt ](\d{2}):(\d{2}):(\d{2})(\.\d+)?([Zz]|[+-](\d{2}):(\d{2}))""")
    private val DAY = Regex("""(\d{4})-(\d{2})-(\d{2})""")

    /**
     * Whether [text] is a date the agent can write: an RFC 3339 moment, or a whole day as
     * `yyyy-MM-dd`, each a day the calendar has.
     */
    fun isDate(text: String): Boolean {
        RFC_3339.matchEntire(text)?.let { match ->
            val g = match.groupValues.map { it.toIntOrNull() }
            val offsetFits = match.groupValues[8].length < 2 || (g[9]!! <= 23 && g[10]!! <= 59)
            return isDay(g[1]!!, g[2]!!, g[3]!!) && g[4]!! <= 23 && g[5]!! <= 59 && g[6]!! <= 59 && offsetFits
        }
        val day = DAY.matchEntire(text) ?: return false
        val (year, month, date) = day.destructured
        return isDay(year.toInt(), month.toInt(), date.toInt())
    }

    private fun isDay(year: Int, month: Int, day: Int): Boolean {
        if (month !in 1..12 || day < 1) return false
        val leap = year % 4 == 0 && (year % 100 != 0 || year % 400 == 0)
        val days = when (month) {
            2 -> if (leap) 29 else 28
            4, 6, 9, 11 -> 30
            else -> 31
        }
        return day <= days
    }

    private fun sentence(text: String): String {
        val trimmed = text.trim()
        return if (trimmed.last() in ".!?") trimmed else "$trimmed."
    }
}
