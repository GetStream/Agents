package io.getstream.agents.android.openui.library

// Schemas specific to the standard library (`openuiLibrary`).
internal object StandardSchemas {
    val card: ComponentSchema = ComponentSchema(
        "Card",
        description = "Styled container. variant: \"card\" (default, elevated) | \"sunk\" (recessed) | \"clear\" " +
            "(transparent). Always full width. Accepts all Stack flex params (default: direction \"column\"). Cards " +
            "flex to share space in row/wrap layouts.",
        props = listOf(
            required("children", array(components(ContentUnions.base + listOf("Tabs", "Carousel", "Stack")))),
            optional("variant", enumeration(listOf("card", "sunk", "clear"))),
            optional("direction", enumeration(listOf("row", "column"))),
            optional("gap", enumeration(listOf("none", "xs", "s", "m", "l", "xl", "2xl"))),
            optional("align", enumeration(listOf("start", "center", "end", "stretch", "baseline"))),
            optional("justify", enumeration(listOf("start", "center", "end", "between", "around", "evenly"))),
            optional("wrap", boolean),
        ),
    )

    val stack: ComponentSchema = ComponentSchema(
        "Stack",
        description = "Flex container. direction: \"row\"|\"column\" (default \"column\"). gap: " +
            "\"none\"|\"xs\"|\"s\"|\"m\"|\"l\"|\"xl\"|\"2xl\" (default \"m\"). align: " +
            "\"start\"|\"center\"|\"end\"|\"stretch\"|\"baseline\". justify: " +
            "\"start\"|\"center\"|\"end\"|\"between\"|\"around\"|\"evenly\".",
        props = listOf(
            required("children", array(any)),
            optional("direction", enumeration(listOf("row", "column"))),
            optional("gap", enumeration(listOf("none", "xs", "s", "m", "l", "xl", "2xl"))),
            optional("align", enumeration(listOf("start", "center", "end", "stretch", "baseline"))),
            optional("justify", enumeration(listOf("start", "center", "end", "between", "around", "evenly"))),
            optional("wrap", boolean),
        ),
    )

    val tabItem: ComponentSchema = ComponentSchema(
        "TabItem",
        description = "value is unique id, trigger is tab label, content is array of components",
        props = listOf(
            required("value", string),
            required("trigger", string),
            required("content", array(components(ContentUnions.base))),
        ),
    )

    val accordionItem: ComponentSchema = ComponentSchema(
        "AccordionItem",
        description = "value is unique id, trigger is section title",
        props = listOf(
            required("value", string),
            required("trigger", string),
            required("content", array(components(ContentUnions.base))),
        ),
    )

    val carousel: ComponentSchema = ComponentSchema(
        "Carousel",
        description = "Horizontal scrollable carousel",
        props = listOf(
            required("children", array(array(components(ContentUnions.base)))),
            optional("variant", enumeration(listOf("card", "sunk"))),
        ),
    )

    val modal: ComponentSchema = ComponentSchema(
        "Modal",
        description = "Modal dialog. open is a reactive \$boolean binding — set to true to open, X/Escape/backdrop " +
            "auto-closes. Put Form with buttons inside children.",
        props = listOf(
            required("title", string),
            binding("open", boolean),
            required("children", array(components(ContentUnions.base))),
            optional("size", enumeration(listOf("sm", "md", "lg"))),
        ),
    )
}
