# OpenUI for Stream Chat AI Flutter components

Shows the interactive UI that an agent writes in [OpenUI Lang](https://github.com/thesysdev/openui) 1.0 in its
replies, through the generative UI of [`stream_chat_flutter_ai`](../stream_chat_flutter_ai).

## Installation

```yaml
dependencies:
  stream_chat_flutter_ai: ^0.3.0
  stream_agents_openui: ^0.3.0
```

Both packages are released together, with the same version.

## Showing replies

With an `OpenUIRenderer` in the conversation's `AIUIHost`, a reply whose UI is OpenUI shows the components its
program describes in place of its text:

```dart
final ui = AIUIHost(
  renderers: [OpenUIRenderer()],
  send: (action) => channel.sendMessage(Message(text: action.label, extraData: action.toCustomData())),
);

AIConversationView(messages: messages, ui: ui)
```

A backend that takes what the person did beside their message, rather than in the message's custom data, gets
`action.label` as the message's text and `action.toJson()` as the action.

While the agent is still writing a reply, the conversation shows it writing until the program has its root
component, and each component comes in as it arrives. A reply that ends without one shows its text. A reply keeps the
values the person entered while the host keeps the reply, so they survive scrolling. Buttons and fields can't be used
until the reply is written, and the program's queries run only then.

When the person taps a button, the host's `send` gets an `AIUIAction` named after the button's action, such as
`continue_conversation`. Its `label`, the person's message, is the button's label, or, when it has none, `AITranslations.uiActionUntitled` (`Continue` in English). Its
payload holds, when there are any, the action's `context`, its other `params`, the agent's own `message` for it when
it differs from the label, and, in a form, the form's name under `form` and its values under `values`. A password is
never sent.

A web, email or phone link the program opens (`AIUILinkSchemes`) goes to the host's `open`, which decides whether it opens,
never to `send`; a link to another app or a file is dropped. The program's queries and mutations run as the host's
`tools`: a query only with a read-only tool, a mutation from the person's tap. A reply's queries run and refresh only
while the reply is on screen and the app is in the foreground, so opening a long conversation runs only the queries of
the replies in view.

Problems with a reply's program, such as a component the library doesn't have or a query whose tool failed, go to the
renderer's `onError` with the reply's message id once the reply is written, so the app can send them back to the agent.
Each comes once while the reply is shown, and again when the agent writes the reply again. So does what a component's
builder throws, which also always goes to `FlutterError.reportError`. Without `onError`, problems are reported in debug
builds only.

A form field checks its `rules` before the form is submitted. A `pattern` is matched in time linear in the value, so a
pattern the agent writes can't freeze the app. A pattern that is very long or large, or uses a lookbehind, a
backreference or a lookahead anywhere but right after a leading `^`, among others, is ignored. A value longer than
4096 UTF-16 code units fails it. So a password pattern without the leading `^`, such as `(?=.*\d)(?=.*[A-Z]).{8,}`,
isn't checked at all: write it as `^(?=.*\d)(?=.*[A-Z]).{8,}`.

## What the agent is told

The host's `capabilities`, which the app sends to its backend, hold the renderer's: the `fence` the agent writes a
reply's program in, `openui-lang`, and the `instructions` its model needs, in Markdown. They are the library's system
prompt, with its components, examples and rules, the app's components and the host's `tools`, each saying whether a
`Query()` may run it. The renderer's `instructions` come first, such as which answers to write as UI:

```dart
final renderer = OpenUIRenderer(instructions: 'Show places as cards, and plans as steps.');
```

## Customization

Each level overrides more than the one before, and the rest keeps its defaults:

1. **The app's Stream theme.** Replies follow its colors, text styles and light and dark mode, with no setup.
2. **`OpenUITheme` / `OpenUIThemeData`**: [the look](#the-look) of OpenUI replies alone.
3. **`StreamComponentFactory` slots**: the design system's buttons, fields and sheets that OpenUI replies are drawn
   with, replaced for the whole app.
4. **`OpenUILibrary.replacing` and `removing`**: [draw a component another way, or take it out](#the-components).
5. **The app's components**: [widgets of your own the agent can place](#the-apps-components).
6. **The renderer's hooks**: `instructions`, `mediaUrl` and `onError`, in [showing replies](#showing-replies).

## The components

`OpenUILibrary.chat`, the default, is OpenUI's chat library, whose programs are a `Card` with the answer in it, and
`OpenUILibrary.standard` its standard library, whose programs are a `Stack`. Both draw their content, data display,
card, layout, list, table, form, button and chart components. The charts are the core package's `ChartView`, drawn in
the app's chart colors (the surrounding `ChartTheme`, then the AI package's default) unless
`OpenUIThemeData.chartPalette` is set.

To draw a component another way, replace its builder; the agent still writes the component as the library describes
it. `buildDefault` draws what the package draws for it:

```dart
final library = OpenUILibrary.chat.replacing('Callout', (context, scope) {
  return BrandFrame(child: scope.buildDefault());
});
final renderer = OpenUIRenderer(library: library);
```

A builder can also reach the parts of a component, its state and its action:

- `children` and `child` give the components placed in a prop, such as a card's `children`. `build` draws one, and
  `scopeOf` reads its props.
- `stateField` reads and writes what a component keeps, such as what a field holds. That is the `$variable` its prop is
  bound to, or else a value kept under its name in the form it is in.
- `watchState` builds again when the reply's state changes.
- `triggerAction` runs a component's `action` as the person's own act, with the state of the form it is in. With
  `validate`, it checks that form first, as the built-in primary `Button` does.

```dart
final library = OpenUILibrary.chat
    // Each of the card's children on a tile of its own.
    .replacing('Card', (context, scope) {
      return Column(
        children: [
          for (final child in scope.children('children'))
            BrandTile(key: ValueKey(child.key), child: scope.build(child)),
        ],
      );
    })
    // A text field that keeps what is typed where the built-in one would.
    .replacing('Input', (context, scope) {
      return scope.watchState((context) {
        final field = scope.stateField(scope.text('name') ?? '', bindingProp: 'value');
        return BrandTextField(
          text: '${field.value ?? ''}',
          enabled: !scope.isStreaming,
          onChanged: field.set,
        );
      });
    })
    // A button that checks its form, then runs its action or continues the
    // conversation with its label.
    .replacing('Button', (context, scope) {
      final label = scope.text('label') ?? '';
      return BrandButton(
        label: label,
        onPressed: scope.isStreaming ? null : () => unawaited(scope.triggerAction(label, validate: true)),
      );
    });
```

Keep a library in a `final` or `static` field rather than making it again in a `build` method. A component taken out
with `removing` isn't in what the agent is told, nor are the notes and examples that name it, and it shows nothing:

```dart
final renderer = OpenUIRenderer(library: OpenUILibrary.chat.removing(['ImageGallery']));
```

## The app's components

The host's `components`, the app's own widgets such as a place card, can be placed by the agent too, wherever the
library's own content goes, such as in a chat `Card`. The agent writes one by its name in PascalCase, `PlaceCard` for
`place_card`, with the component's parameters as its arguments, in order:

```dart
final ui = AIUIHost(
  components: const [PlaceCardComponent()],
  renderers: [OpenUIRenderer()],
  send: (action) => channel.sendMessage(Message(text: action.label, extraData: action.toCustomData())),
);
```

```
naum = PlaceCard("Monastery of Saint Naum", "Take the 10:00 boat")
```

The component shows nothing while its values don't fit its parameters and the agent is still writing them. Once the
reply is written, values that don't fit, and anything the component throws, are handled as a builder's error. An
event the component reports with `emit` is sent as an `AIUIAction` named after the event, with the label the
component gave and its payload, to which `component` (the app's name for it, such as `place_card`) is added.

A component whose name is already taken, by one of the library's components or by an earlier app component, is left
out, and reported in debug builds.

## The look

A reply's OpenUI is drawn with the app's Stream design system, so it follows light and dark mode. An
`OpenUIThemeData` given to the renderer, or an `OpenUITheme` above the conversation, overrides any of its colors,
spacing, corner radii and text styles; the values it leaves unset still come from the Stream theme:

```dart
final renderer = OpenUIRenderer(
  theme: OpenUIThemeData(accent: const Color(0xFFE65100)),
);
```

Buttons, check boxes, switches, fields, images, spinners and sheets are the design system's own components, so the
component builders an app registers with `StreamComponentFactory` (`button`, `checkbox`, `toggleSwitch`, `textInput`,
`networkImage`, `loadingSpinner`, `sheetHeader`) draw them in OpenUI replies too. A password field is never given to
the `textInput` builder.

Images load only from web links contained in the program text or given by one of its tools, so an image can't send
what the person types to a server. They load through the renderer's `mediaUrl`, which loads web links unless it is
given another function.

The [example](example) shows a conversation whose replies are OpenUI, one of them written line by line as an agent
streams it, and a gallery of the programs the library's prompts teach the model with, one with every chart type. It
lists each action the agent would get.

## Translations

The texts the components draw or read out themselves, such as a table's page controls, a date picker's labels and the
errors of a form's `rules`, come from `OpenUITranslations`, in English by default. An implementation for another
language is registered per locale with `OpenUITranslationsDelegate`, or pinned over part of the tree with
`OpenUITranslationsScope`. Numbers, such as a form rule's limit or a metric's trend, reach it as numbers, which a
translation formats as its language needs, for example with `intl`:

```dart
class DutchOpenUITranslations implements OpenUITranslations {
  const DutchOpenUITranslations();

  @override
  String validationMin(num min) => 'Minstens ${NumberFormat.decimalPattern('nl').format(min)}';

  // ...and every other text.
}

MaterialApp(
  localizationsDelegates: const [
    OpenUITranslationsDelegate({'nl': DutchOpenUITranslations()}),
    GlobalMaterialLocalizations.delegate,
    GlobalWidgetsLocalizations.delegate,
  ],
  supportedLocales: const [Locale('en'), Locale('nl')],
  home: ...,
)
```

The texts of the components `stream_chat_flutter_ai` draws, such as a code block's copy button, come from its
`AITranslations`.

## Tests

The OpenUI Lang 1.0 conformance suites it is tested against are vendored, unchanged, with their license, in the
repository's
[`stream_agents_openui_conformance`](https://github.com/GetStream/stream-chat-flutter-ai/tree/main/packages/stream_agents_openui_conformance)
package, which isn't published.

## License

OpenUI is MIT licensed. This package's language runtime, component library definitions, prompt text and components
are derived from it; see [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES).
