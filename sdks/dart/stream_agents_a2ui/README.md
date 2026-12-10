# A2UI for Stream Agents

Show the interactive UI an agent writes in [A2UI](https://a2ui.org) 1.0 in its replies: cards, forms, lists, buttons and
more, drawn in your app's `AITheme`, in light and dark.

This package is a renderer for the generative UI of [`stream_agents_ui`](../stream_agents_ui). When the person taps a
button, the agent gets it as their next message.

- [Installation](#installation)
- [Quickstart](#quickstart)
- [Renderer options](#renderer-options)
- [Handling actions, links and tools](#handling-actions-links-and-tools)
- [What the agent is told](#what-the-agent-is-told)
- [Components](#components)
- [Theming](#theming)
- [Customising](#customising)
- [Errors](#errors)
- [Video and audio](#video-and-audio)
- [Localization](#localization)
- [More](#more)

## Installation

```yaml
dependencies:
  stream_agents_ui: ^0.9.0
  stream_agents_a2ui: ^0.9.0
```

The Stream Agents packages are released together, with the same version.

## Quickstart

Set `format: a2ui` under the `ui:` key of the agent's `agent.yaml`, so it answers with A2UI when a card helps. In the
app, add an `A2UIRenderer` to an `AIUIHost` and give the host to the conversation's view:

```dart
final ui = AIUIHost(
  renderers: [A2UIRenderer()],
  send: controller.sendUIAction,
);

AgentSessionView(controller: controller, ui: ui);
```

`controller` is your `AgentSessionController`. The host keeps each reply's state, so keep it as long as the screen and
`dispose()` it with the controller. `VoiceView` in `stream_agents_voice` takes the same `ui:`.

A reply shows its A2UI when its message carries a document in the A2UI format, which the router stores for a reply the
agent wrote one in: the `AIMessage` returns it as its `uiDocument`.

What the person sees:

- While the agent writes, the reply's text shows until the first surface arrives. Then each part comes in as it
  arrives.
- A reply shows its surfaces in place of its text. They keep what the person entered while the host keeps the reply, so
  a form survives scrolling.
- A tap on a button sends the host an action, which `sendUIAction` sends to the agent once its reply is written.

## Renderer options

| Option | What it does | Default | Change it to |
| --- | --- | --- | --- |
| `catalog` | The builder for each component type. | `A2UICatalog.basic` | Draw a component your way, or [remove one](#customising). |
| `catalogId` | The id the agent names your catalog by. A surface that names no catalog gets this one. | `A2UIRenderer.defaultCatalogId` (`getstream.io:app-catalog`, the one `agent.yaml`'s `ui:` tells the agent) | Match the id your own prompt uses. |
| `instructions` | Text placed before A2UI's own instructions in the host's `capabilities`. | none | Say which answers to write as UI, for a backend that writes its own prompt. |
| `theme` | Overrides for the look of every surface. | none | Brand colors, fonts or corners; see [Theming](#theming). |
| `mediaUrl` | Gives the URL each image, video and audio clip loads from, or `null` to not load it. | `A2UIRenderer.webUrl`: web links only | Load from your own CDN or proxy, or allow other schemes. |
| `onError` | Receives the problems with a reply's A2UI. | debug builds only | Log or report them; see [Errors](#errors). |

```dart
final renderer = A2UIRenderer(
  instructions: 'Show places as cards, and plans as a list of steps.',
  mediaUrl: (url) => url.host == 'cdn.example.com' ? url : null,
);
```

## Handling actions, links and tools

**Actions.** A button whose action names an event calls the host's `send` with an `AIUIAction`:

- `name` is the event's name.
- `label`, the person's message, is the text of the button's child, or else the event's name in words (`Submit form`
  for `submit_form`). It is never the agent's own words.
- `payload` holds `surfaceId`, `sourceComponentId`, `context` (the values the agent asked for), the agent's
  `userMessage` when it wrote one, and the surface's `dataModel` when the agent asked for it.

`AgentSessionController.sendUIAction` sends `label` as the person's message and `toJson()` as its `ui_action`. An
action larger than the router takes (`AIUIAction.maxBytes`) is not sent, and the controller reports it.

**Links.** A link a button's action opens goes to the host's `open`, and only when the host's `canOpen` lets it: a
link of one of the host's `linkSchemes`, web and email links by default. Give the host your own `open` to open links
in your app.

**Tools.** A function the agent's UI calls that no catalog has runs as one of the host's `tools`, the app's
`AgentTool`s. A tool the host's `readOnlyTools` names runs whenever the UI calls it; any other only from the person's
tap.

## What the agent is told

The agent's `agent.yaml` tells it: `ui: {format: a2ui}` compiles A2UI's protocol and the basic catalog into its
prompt, `keep` names the basic components to offer, and `components` (`ui/components.json`) describes your own. Keep
those in step with what your catalog draws and the host's `components`.

The host's `capabilities` hold the same for a backend that writes its own prompt. The renderer's part holds:

- `fence`: the fenced block the agent writes a reply's A2UI in (`A2UIRenderer.fence`).
- `catalog_id`: the id it names your catalog by.
- `instructions`: Markdown that explains the protocol, lists the host's `tools`, and describes the components as JSON
  Schema: the basic ones your `catalog` draws, and your own.

Your `instructions` come first. A component you take out of the catalog is left out of the `capabilities`, and one the
agent writes anyway is reported to `onError` as a component the catalog doesn't have.

## Components

`A2UICatalog.basic` draws all 18 components of A2UI's basic catalog. The
[component reference](doc/components.md)
lists each one's properties, what it writes to the surface's data model, how it is checked and drawn, and its edge
cases.

| Component | Shows | Writes to the data model | Runs an action |
| --- | --- | --- | --- |
| [`Text`](doc/components.md#text) | Markdown text, in a body or caption style | | |
| [`Image`](doc/components.md#image) | An image, in a box sized by its variant | | |
| [`Icon`](doc/components.md#icon) | A named icon, or a shape drawn from an SVG path | | |
| [`Video`](doc/components.md#video) | A poster; plays the video when tapped | | |
| [`AudioPlayer`](doc/components.md#audioplayer) | A play button and a caption | | |
| [`Row`](doc/components.md#row), [`Column`](doc/components.md#column) | Children side by side, or one below the other, with weights | | |
| [`List`](doc/components.md#list) | Children in a column, or in a row that scrolls; may be a template over a list | | |
| [`Card`](doc/components.md#card) | One child on the surface color | | |
| [`Divider`](doc/components.md#divider) | A horizontal or vertical line | | |
| [`Tabs`](doc/components.md#tabs) | Tab titles over the selected tab's child | | |
| [`Modal`](doc/components.md#modal) | A trigger that opens a sheet with its content | | Its trigger's, if a `Button` |
| [`Button`](doc/components.md#button) | A button, disabled while one of its checks fails | | Yes |
| [`TextField`](doc/components.md#textfield) | A text field: short, long, number or secret | The text | |
| [`CheckBox`](doc/components.md#checkbox) | A check box with a label | `true` or `false` | |
| [`ChoicePicker`](doc/components.md#choicepicker) | Options to pick one or several of, as rows or chips, filterable | The picked values | |
| [`Slider`](doc/components.md#slider) | A slider over a range, with optional steps | The number | |
| [`DateTimeInput`](doc/components.md#datetimeinput) | A date, a time, or both, picked in the device's pickers | An ISO 8601 date or time | |

## Theming

A reply is drawn with Stream's design system (`stream_core_flutter`): its values come from the app's `StreamTheme`,
or the design system's light or dark default, with the colors your app's `AITheme` sets over it, so a card follows
the app's brand and light and dark mode with no setup. `primaryColor` is the accent, `onPrimaryColor` the text on
it, `surfaceSubtleColor` a card, `surfaceColor` what is set into a card, and the text, border, error, success and
warning colors are the `AITheme` colors of the same name. Text styles, spacing and corner radii are the Stream
theme's.

Override any value with an `A2UIThemeData`; what you leave unset still comes from the Stream theme.

```dart
final renderer = A2UIRenderer(theme: A2UIThemeData(accent: const Color(0xFFE65100), cornerRadius: 8));
```

A value that depends on the context goes in an `A2UITheme` above the conversation, which is read each time a reply
builds. `A2UITheme.merge` layers over an enclosing one:

```dart
A2UITheme(
  data: A2UIThemeData(cornerRadius: 8),
  child: AgentSessionView(controller: controller, ui: ui),
)
```

Buttons, fields, check boxes, images and sheets are the design system's components (`StreamButton`,
`StreamTextInput`, `StreamCheckbox`, `StreamNetworkImage`, its sheet), drawn with this theme, so the component
builders an app registers with `StreamComponentFactory` apply to them too. To draw one another way, replace its
builder in the catalog, below.

## Customising

### Replace or remove a component

The agent still writes the component as A2UI describes it. Only how it is drawn changes.

```dart
final catalog = A2UICatalog.basic
    .replacing('Card', (context, scope) {
      final child = scope.child();
      return BrandCard(child: child == null ? null : scope.build(child));
    })
    .removing(['Video']);

final renderer = A2UIRenderer(catalog: catalog);
```

Keep a catalog in a `final` or `static` field. A catalog made again in a `build` method is never equal to the last one,
and everything drawn with it builds again.

### Write your own builder

A builder is a function `Widget Function(BuildContext, A2UIComponentScope)`. The scope is what the agent wrote for one
component, with bindings already resolved. It builds again when the properties or children change.

| Read | |
| --- | --- |
| `id`, `type` | The component's id and type. |
| `value(name)` | A property as JSON, or `null`. |
| `string(name)` | A property as text: numbers, booleans, lists and maps are converted. `null` only when it is missing. |
| `number(name)`, `boolean(name)`, `stringList(name)` | A property as that type, or `null` when it isn't one. A numeric string counts as a number. |
| `hint(name)` | A style property such as `variant`, as the agent wrote it, never read from the data model. |
| `isBound(name)` | Whether the property is bound to the data model, so `write` can change it. |
| `child([name])`, `children([name])` | One child, or the list of children, as `A2UIChild`s. A child that shows nothing is left out. |
| `isValid`, `validationErrors` | Whether none of the component's checks blocks it, and their messages. |
| `hasAction` | Whether the agent gave the component an `action`. |

| Act | |
| --- | --- |
| `build(child)` | The widget of a child, drawn with the surface's catalog. |
| `write(name, value)` | Write a value to the data model path the property is bound to. |
| `performAction()` | Run the component's action as the person's own act. Call it only from their gesture. |

An `A2UIChild` has an `id`, a `key` that stays the same while the agent updates the surface (use it for
`ValueKey`), and a `weight` in a `Row` or `Column`.

A complete input: a switch that writes `true` or `false`, shows its failing checks, and runs its action.

```dart
Widget buildSwitch(BuildContext context, A2UIComponentScope scope) {
  final errors = scope.validationErrors;
  return Column(
    mainAxisSize: MainAxisSize.min,
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      SwitchListTile(
        title: Text(scope.string('label') ?? ''),
        value: scope.boolean('value') ?? false,
        // Read-only when the agent didn't bind the value to the data model.
        onChanged: scope.isBound('value')
            ? (value) {
                scope.write('value', value);
                if (scope.hasAction) scope.performAction();
              }
            : null,
      ),
      for (final error in errors) Text(error, style: const TextStyle(color: Colors.red)),
    ],
  );
}

final catalog = A2UICatalog.basic.replacing('CheckBox', buildSwitch);
```

### Place your app's components

The host's `components` are your own widgets, such as a place card, that the agent places too. It writes one by its name
in PascalCase, `PlaceCard` for `place_card`, with the component's parameters as properties, each a value or bound to the
surface's data:

```dart
final ui = AIUIHost(
  components: const [PlaceCardComponent()],
  renderers: [A2UIRenderer()],
  send: send,
);
```

```json
{"id": "naum", "component": "PlaceCard", "title": "Monastery of Saint Naum", "note": {"@path": "/boat"}}
```

- The component shows nothing while its values don't fit its parameters, such as while the agent is still writing them.
  Once the reply is written, values that don't fit, a missing required value, and anything the component throws are
  reported to `onError`.
- An event the component reports with `emit` is sent as an `AIUIAction` named after the event, with the label you gave
  and your payload, plus `component` (your name for it, such as `place_card`), `surfaceId` and `sourceComponentId`.
- An app component holds no other components and no `action`. One the agent can't place, such as one named like a basic
  component or with a parameter named `id` or `weight`, is left out and logged in debug builds.

## Errors

`onError` receives an `A2UIError` and the id of the reply it is in:

```dart
final renderer = A2UIRenderer(
  onError: (error, messageId) {
    debugPrint('A2UI problem in $messageId: ${error.code} ${error.message} (${error.surfaceId}${error.path ?? ''})');
  },
);
```

An `A2UIError` has a `code`, a `message` written for the developer of the agent, the `surfaceId` it is on, and a JSON
pointer `path` to where it is (`/version` for the message's version, `/text` for a component's property), when known.

Each problem arrives once, after the frame being built, so you can rebuild in the handler. It arrives again only if the
reply's messages changed rather than grew. Problems are values and are never thrown.

Without an `onError`, problems are reported in debug builds only. Messages that aren't JSON objects, and a finished
reply whose components don't form a whole tree, are reported in debug builds only, even with one.

| `A2UIErrorCode` | Means |
| --- | --- |
| `validationFailed` | A message, component or value doesn't match what A2UI or the catalog allows. |
| `unallowedParent`, `unallowedChild` | A component is placed where its catalog doesn't allow it. |
| `integrityError` | Messages contradict each other or the surfaces they name, such as an update for a surface that doesn't exist. |
| `invalidFunctionCall` | A function call the agent asked for can't run. |
| `expressionError` | A binding or function call can't be evaluated. |
| `executionError` | A function, an action or a builder failed while it ran. |
| `catalogNotFound` | A surface or component names a catalog this package doesn't have. |
| `recursionLimitExceeded` | Components hold each other, or nest or expand too far to build. |
| `unknownComponentType` | A component's type isn't in the catalog. |
| `invalidAction` | An action names no event or function. |
| `dataError` | A data model path can't be read or written. |
| `stateError` | Messages contradict a surface's own state. |

The codes are A2UI's, and this package doesn't report every one. A code is a string, so a code A2UI adds later still
arrives.

## Video and audio

A `Video` shows its poster and an `AudioPlayer` its description. Neither loads its media until the person taps play.
Media loads only from web links, unless you give the renderer another `mediaUrl`.

- **Android.** The app needs the `INTERNET` permission in its manifest (Flutter adds it only to debug and profile
  builds). Media over plain `http` also needs `android:usesCleartextTraffic="true"` on `<application>`.
- **macOS.** A sandboxed app needs the `com.apple.security.network.client` entitlement.
- **iOS and macOS.** Media over plain `http` needs `NSAllowsArbitraryLoadsForMedia` under `NSAppTransportSecurity` in
  `Info.plist`. That covers video and audio, not a video's poster or an `Image`, which need an ATS exception for their
  domain.
- Media over `https` needs nothing more.

A player is let go, and starts again from the beginning, when another screen is pushed over it. It plays on under a
bottom sheet or a dialog, such as a `Modal`. Players don't pause each other. When the app goes to the background, a
video pauses; audio keeps playing on Android, and on iOS follows the app's audio session and background modes.

## Localization

The components draw a few words of their own: the labels a screen reader reads for the play and pause buttons of a
`Video` and an `AudioPlayer`. They come from an `A2UITranslations`, in English by default. The rest, such as a date
input's date and a sheet's scrim label, come from Flutter's `MaterialLocalizations`.

Implement `A2UITranslations` for each language, rather than extending `DefaultA2UITranslations`, so a string added
later is a compile error instead of English in your app:

```dart
class DutchA2UITranslations implements A2UITranslations {
  const DutchA2UITranslations();

  @override
  String get playMedia => 'Afspelen';

  @override
  String get pauseMedia => 'Pauzeren';
}
```

Register them per locale with an `A2UITranslationsDelegate`:

```dart
MaterialApp(
  localizationsDelegates: const [
    A2UITranslationsDelegate({'nl': DutchA2UITranslations()}),
    GlobalMaterialLocalizations.delegate,
    GlobalWidgetsLocalizations.delegate,
  ],
  supportedLocales: const [Locale('en'), Locale('nl')],
  home: ...,
)
```

Keys take `Locale.toString()`'s form, such as `'nl'` or `'pt_BR'`, and a locale with no entry renders English. To pin
one language over part of the tree instead, wrap it in an `A2UITranslationsScope`, which wins over the delegate and
reaches the sheet a `Modal` opens.

## More

- [Component reference](doc/components.md): each component's properties, what it writes to the data model, how it is
  checked and drawn, and its edge cases.
- [`flutter_assistant`](https://github.com/GetStream/Agents/tree/main/examples/voice_agents/flutter_assistant): an
  assistant whose agent answers with cards.
- The A2UI conformance suites run against this package in the repository's unpublished
  `stream_agents_a2ui_conformance` package.

## License

Apache License 2.0; see [LICENSE](LICENSE). It implements A2UI, whose notices are in
[THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES).
