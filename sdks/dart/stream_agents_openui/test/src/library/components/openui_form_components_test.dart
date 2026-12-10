import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/core/openui_action_event.dart';
import 'package:stream_agents_openui/src/core/openui_node.dart';
import 'package:stream_agents_openui/src/core/openui_runtime.dart';
import 'package:stream_agents_openui/src/library/components/openui_fields.dart';
import 'package:stream_agents_openui/src/library/openui_library.dart';
import 'package:stream_agents_openui/src/library/openui_theme.dart';
import 'package:stream_agents_openui/src/library/support/openui_pickers.dart';
import 'package:stream_agents_openui/src/view/openui_view.dart';
import 'package:stream_core_flutter/core.dart';

import '../../openui_test_app.dart';

final _library = OpenUILibrary.standard;

Future<(OpenUIRuntime, List<OpenUIActionEvent>)> _pump(
  WidgetTester tester,
  String program, {
  bool isStreaming = false,
}) async {
  final runtime = testRuntime(library: _library);
  addTearDown(runtime.dispose);
  final events = <OpenUIActionEvent>[];
  runtime.actions.listen(events.add);
  await pumpOpenUI(tester, runtime, program: program, isStreaming: isStreaming, library: _library);
  await tester.pump();
  return (runtime, events);
}

const _contact = '''
root = Card([form])
form = Form("contact", buttons, [name, pass])
name = FormControl("Name", Input("name", "Your name", "text", {required: true, minLength: 2}), "As on your ID")
pass = FormControl("Password", Input("secret", "", "password"))
buttons = Buttons([send, later])
send = Button("Send", @ToAssistant("Send"))
later = Button("Later", @ToAssistant("Later"), "secondary")
''';

void main() {
  group('Form', () {
    testWidgets('a FormControl shows its label, a required mark and its hint', (tester) async {
      await _pump(tester, _contact);

      expect(
        find.byWidgetPredicate(
          (widget) => widget is RichText && widget.text.toPlainText(includeSemanticsLabels: false) == 'Name *',
        ),
        findsOneWidget,
      );
      expect(find.text('As on your ID'), findsOneWidget);
    });

    testWidgets('a single field is named by its FormControl label, and a required one reads as required', (
      tester,
    ) async {
      final handle = tester.ensureSemantics();
      await _pump(tester, _contact);

      final name = tester.getSemantics(find.byType(TextField).first);
      expect(name.label, 'Name');
      expect(name, isSemantics(isRequired: true));
      // The password has an empty placeholder, so the label is all it is named by.
      final password = tester.getSemantics(find.byType(TextField).last);
      expect(password.label, 'Password');
      expect(password, isNot(isSemantics(isRequired: true)));
      handle.dispose();
    });

    testWidgets('a Select, a DatePicker and a TextArea are named by their FormControl label', (tester) async {
      final handle = tester.ensureSemantics();
      await _pump(tester, '''
root = Stack([form])
form = Form("f", buttons, [FormControl("Size", Select("size", [SelectItem("s", "Small")])), FormControl("Day", DatePicker("day")), FormControl("Notes", TextArea("notes"))])
buttons = Buttons([Button("Send", @ToAssistant("Send"))])
''');

      final fields = find.byType(TextField);
      expect(tester.getSemantics(fields.at(0)).label, contains('Size'));
      expect(tester.getSemantics(fields.at(1)).label, contains('Day'));
      expect(tester.getSemantics(fields.at(2)).label, contains('Notes'));
      handle.dispose();
    });

    testWidgets('an Input writes its value and type under the form', (tester) async {
      final (runtime, _) = await _pump(tester, _contact);

      await tester.enterText(find.byType(TextField).first, 'Ann');
      await tester.pump();

      expect(runtime.fieldValue('contact', 'name'), const OpenUIString('Ann'));
      final form = runtime.state.value['contact']! as OpenUIObject;
      expect((form.fields['name']! as OpenUIObject).fields['componentType'], const OpenUIString('Input'));
    });

    testWidgets('a field is checked when it loses focus, and its error hides while it is edited', (tester) async {
      await _pump(tester, _contact);

      await tester.enterText(find.byType(TextField).first, 'A');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      FocusManager.instance.primaryFocus?.unfocus();
      await tester.pump();
      expect(find.text('Must be at least 2 characters'), findsOneWidget);
      expect(find.text('As on your ID'), findsNothing);

      await tester.enterText(find.byType(TextField).first, 'An');
      await tester.pump();
      expect(find.text('Must be at least 2 characters'), findsNothing);
    });

    testWidgets('a primary button checks the form and runs nothing while a field fails', (tester) async {
      final (_, events) = await _pump(tester, _contact);

      await tester.tap(find.text('Send'));
      await tester.pump();

      expect(events, isEmpty);
      expect(find.text('This field is required'), findsOneWidget);
    });

    testWidgets('a secondary button runs without checking the form', (tester) async {
      final (_, events) = await _pump(tester, _contact);

      await tester.tap(find.text('Later'));
      await tester.pump();

      expect(events.single.label, 'Later');
      expect(events.single.formName, 'contact');
      expect(find.text('This field is required'), findsNothing);
    });

    testWidgets('a primary button sends the form state without the password', (tester) async {
      final (_, events) = await _pump(tester, _contact);

      await tester.enterText(find.byType(TextField).first, 'Ann');
      await tester.enterText(find.byType(TextField).last, 'hunter2');
      await tester.tap(find.text('Send'));
      await tester.pump();

      final event = events.single;
      expect(event.type, OpenUIActionEvent.continueConversation);
      expect(event.message, 'Send');
      final form = event.formState['contact']! as OpenUIObject;
      expect(form.fields.keys, ['name']);
      expect(event.formState.toString(), isNot(contains('hunter2')));
    });

    testWidgets('a password is obscured', (tester) async {
      await _pump(tester, _contact);

      expect(tester.widget<TextField>(find.byType(TextField).last).obscureText, isTrue);
    });

    testWidgets('a password is as tall as the other fields and ends with the done action', (tester) async {
      await _pump(tester, _contact);

      final plain = tester.getSize(find.byType(StreamTextInput).first);
      print(
        'SIZES $plain ${tester.getSize(find.byType(TextField).last)} ${tester.getSize(find.byType(TextField).first)}',
      );
      final password = tester.getSize(find.byType(TextField).last);
      expect(password.height, plain.height);
      expect(tester.widget<TextField>(find.byType(TextField).last).textInputAction, TextInputAction.done);
    });

    testWidgets('a field already holding a value shows it in its first frame, not its placeholder', (tester) async {
      final runtime = testRuntime(library: _library);
      addTearDown(runtime.dispose);
      runtime.update(
        r'''
$city = "Oslo"
root = Stack([Form("f", Buttons([Button("Go")]), [FormControl("City", Input("city", "Pick a city", "text", {}, $city))])])
''',
        isStreaming: false,
      );
      await tester.pumpWidget(testApp(OpenUIView(runtime: runtime, library: _library)));

      final hint = find.ancestor(of: find.text('Pick a city'), matching: find.byType(AnimatedOpacity));
      expect(tester.widget<AnimatedOpacity>(hint.first).opacity, 0);
      expect(find.text('Oslo'), findsOneWidget);
    });

    testWidgets('a field the reply takes the focus from is not checked while it streams again', (tester) async {
      final (runtime, _) = await _pump(tester, _contact);

      await tester.tap(find.byType(TextField).first);
      await tester.pump();
      runtime.update(_contact, isStreaming: true);
      await tester.pump();
      await tester.pump();

      expect(find.text('This field is required'), findsNothing);
    });

    testWidgets('a primary button whose plan neither talks nor mutates skips the check', (tester) async {
      final (runtime, _) = await _pump(tester, r'''
$done = false
root = Stack([Form("f", Buttons([Button("Mark", Action([@Set($done, true)]))]), [FormControl("N", Input("n", "", "text", {required: true}))])])
''');

      await tester.tap(find.text('Mark'));
      await tester.pump();

      expect(runtime.state.value[r'$done'], const OpenUIBool(true));
      expect(find.text('This field is required'), findsNothing);
    });

    testWidgets('fields and buttons are disabled while the reply streams', (tester) async {
      await _pump(tester, _contact, isStreaming: true);

      expect(tester.widget<TextField>(find.byType(TextField).first).enabled, isFalse);
      expect(tester.widget<StreamButton>(find.widgetWithText(StreamButton, 'Send')).props.onPressed, isNull);
    });
  });

  group('bound fields', () {
    testWidgets('an Input shows its variable as it changes and writes it back', (tester) async {
      final (runtime, _) = await _pump(tester, r'''
$q = "hi"
root = Stack([Input("q", "", "text", null, $q), Button("Set", @Set($q, "there"))])
''');
      expect(find.text('hi'), findsOneWidget);

      await tester.tap(find.text('Set'));
      await tester.pump();
      await tester.pump();
      expect(find.text('there'), findsOneWidget);

      await tester.enterText(find.byType(TextField), 'typed');
      await tester.pump();
      expect(runtime.state.value[r'$q'], const OpenUIString('typed'));
    });
  });

  group('bound defaults', () {
    const radio =
        r'RadioGroup("plan", [RadioItem("Free", "", "free"), RadioItem("Pro", "", "pro")], "pro", null, $plan)';
    const checks = r'CheckBoxGroup("o", [CheckBoxItem("A", "", "a", true), CheckBoxItem("B", "", "b")], null, $o)';
    const slider = r'Slider("v", "continuous", 0, 100, null, [25], null, null, $v)';

    for (final (name, field, variable) in [
      ('RadioGroup', radio, r'$plan'),
      ('CheckBoxGroup', checks, r'$o'),
      ('Slider', slider, r'$v'),
    ]) {
      testWidgets('a $name leaves an unset variable unset, and publishes nothing', (tester) async {
        final runtime = testRuntime(library: _library);
        addTearDown(runtime.dispose);
        final updates = <Object?>[];
        runtime.stateUpdates.listen(updates.add);
        await pumpOpenUI(tester, runtime, program: '$variable = null\nroot = Stack([$field])', library: _library);
        await tester.pump();

        expect(runtime.state.value[variable], OpenUINull.instance);
        expect(updates, isEmpty);
      });
    }

    testWidgets('a variable that has a value keeps it', (tester) async {
      final (runtime, _) = await _pump(tester, '''
\$plan = "free"
\$o = {a: false, b: true}
\$v = [60]
root = Stack([$radio, $checks, $slider])
''');

      expect(runtime.state.value[r'$plan'], const OpenUIString('free'));
      expect(runtime.state.value[r'$o'], OpenUIValue.fromJson(const {'a': false, 'b': true}));
      expect(runtime.state.value[r'$v'], OpenUIValue.fromJson(const [60]));
    });

    testWidgets('a required bound RadioGroup asks for a choice until the person makes one', (tester) async {
      final (_, events) = await _pump(tester, r'''
$plan = null
root = Stack([Form("f", Buttons([Button("Go", @ToAssistant("Go"))]), [FormControl("P", RadioGroup("plan", [RadioItem("Free", "", "free"), RadioItem("Pro", "", "pro")], "pro", {required: true}, $plan))])])
''');

      await tester.tap(find.text('Go'));
      await tester.pump();
      expect(events, isEmpty);
      expect(find.text('This field is required'), findsOneWidget);

      await tester.tap(find.text('Pro'));
      await tester.tap(find.text('Go'));
      await tester.pump();
      expect(events, hasLength(1));
    });
  });

  group('choices', () {
    testWidgets('a Select opens its options and writes the one chosen', (tester) async {
      final (runtime, _) = await _pump(tester, '''
root = Stack([Select("size", [SelectItem("s", "Small"), SelectItem("l", "Large")], "Pick one")])
''');
      expect(find.text('Pick one'), findsOneWidget);

      await tester.tap(find.text('Pick one'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Large'));
      await tester.pumpAndSettle();

      expect(runtime.fieldValue(null, 'size'), const OpenUIString('l'));
      expect(find.text('Large'), findsOneWidget);
    });

    testWidgets('a CheckBoxGroup keeps its defaults once the reply ends, and writes each toggle', (tester) async {
      const program = '''
root = Stack([CheckBoxGroup("opts", [CheckBoxItem("A", "", "a", true), CheckBoxItem("B", "", "b")])])
''';
      final (runtime, _) = await _pump(tester, program, isStreaming: true);
      expect(runtime.fieldValue(null, 'opts'), isNull);

      runtime.update(program, isStreaming: false);
      await pumpOpenUI(tester, runtime, library: _library);
      await tester.pump();
      expect(runtime.fieldValue(null, 'opts'), OpenUIValue.fromJson(const {'a': true, 'b': false}));

      await tester.tap(find.text('B'));
      await tester.pump();
      expect(runtime.fieldValue(null, 'opts'), OpenUIValue.fromJson(const {'a': true, 'b': true}));
      expect(tester.widgetList<StreamCheckbox>(find.byType(StreamCheckbox)).map((box) => box.props.value), [
        true,
        true,
      ]);
    });

    testWidgets('a SwitchGroup draws switches', (tester) async {
      await _pump(tester, 'root = Stack([SwitchGroup("s", [SwitchItem("Wifi", "", "wifi", true)])])');

      expect(tester.widget<StreamSwitch>(find.byType(StreamSwitch)).props.value, isTrue);
    });

    testWidgets('a RadioGroup keeps its default and writes the value tapped', (tester) async {
      final (runtime, _) = await _pump(tester, '''
root = Stack([RadioGroup("plan", [RadioItem("Free", "", "free"), RadioItem("Pro", "", "pro")], "free")])
''');
      expect(runtime.fieldValue(null, 'plan'), const OpenUIString('free'));

      await tester.tap(find.text('Pro'));
      await tester.pump();

      expect(runtime.fieldValue(null, 'plan'), const OpenUIString('pro'));
      expect(
        tester.getSemantics(find.text('Pro')),
        matchesSemantics(
          isInMutuallyExclusiveGroup: true,
          hasCheckedState: true,
          isChecked: true,
          isButton: true,
          hasEnabledState: true,
          isEnabled: true,
          isFocusable: true,
          hasTapAction: true,
          hasFocusAction: true,
          label: 'Pro',
          isSelected: true,
          hasSelectedState: true,
        ),
      );
    });

    testWidgets('Chips choose several, and a single choice clears when tapped again', (tester) async {
      final (runtime, _) = await _pump(tester, '''
root = Stack([Chips("tags", "multiple", [ChipItem("a", "A"), ChipItem("b", "B")]), Chips("one", "single", [ChipItem("x", "X")])])
''');

      await tester.tap(find.text('A'));
      await tester.pump();
      await tester.tap(find.text('B'));
      await tester.pump();
      expect(runtime.fieldValue(null, 'tags'), OpenUIValue.fromJson(const ['a', 'b']));

      await tester.tap(find.text('X'));
      await tester.pump();
      expect(runtime.fieldValue(null, 'one'), const OpenUIString('x'));
      await tester.tap(find.text('X'));
      await tester.pump();
      expect(runtime.fieldValue(null, 'one'), OpenUINull.instance);
    });

    testWidgets('a disabled chip can not be chosen', (tester) async {
      final (runtime, _) = await _pump(
        tester,
        'root = Stack([Chips("t", "multiple", [ChipItem("a", "A", null, true)])])',
      );

      await tester.tap(find.text('A'));
      await tester.pump();

      expect(runtime.fieldValue(null, 't'), isNull);
    });

    testWidgets('OptionCards choose one by default', (tester) async {
      final (runtime, _) = await _pump(tester, '''
root = Stack([OptionCards("plan", null, [OptionCard("a", "Basic"), OptionCard("b", "Plus")])])
''');

      await tester.tap(find.text('Basic'));
      await tester.pump();
      await tester.tap(find.text('Plus'));
      await tester.pump();

      expect(runtime.fieldValue(null, 'plan'), const OpenUIString('b'));
    });

    testWidgets('OptionCards in a form keep fitting their content as it streams in', (tester) async {
      const program = '''
root = Card([form])
form = Form("trip", buttons, [control])
buttons = Buttons([send])
send = Button("Plan", @ToAssistant("Plan"))
control = FormControl("Trip Type", cards, "What kind of trip are you planning?")
cards = OptionCards("trip-type", "single", [oc1, oc2, oc3, oc4], { required: true })
oc1 = OptionCard("adventure", "Adventure", "Hiking, trekking & outdoor activities", oc1icon)
oc1icon = Icon("mountain", "nature")
oc2 = OptionCard("beach", "Beach & Relaxation", "Sun, sand & leisure", oc2icon)
oc2icon = Icon("waves", "nature")
oc3 = OptionCard("cultural", "Cultural & Historical", "Museums, heritage & local experiences", oc3icon)
oc3icon = Icon("landmark", "buildings")
oc4 = OptionCard("city", "City Break", "Urban exploration & nightlife", oc4icon)
oc4icon = Icon("building-2", "buildings")
''';
      final runtime = testRuntime(library: _library);
      addTearDown(runtime.dispose);
      runtime.update('', isStreaming: true);
      await tester.pumpWidget(
        testApp(
          SingleChildScrollView(
            child: OpenUIView(runtime: runtime, library: _library),
          ),
        ),
      );

      // A card that grows while its row mates don't must not be laid out again
      // at the row's old height, which overflows it.
      for (var end = 7; end < program.length + 7; end += 7) {
        final done = end >= program.length;
        runtime.update(program.substring(0, done ? program.length : end), isStreaming: !done);
        await tester.pump();
        expect(tester.takeException(), isNull, reason: 'at $end characters');
      }
    });
  });

  group('Slider', () {
    testWidgets('keeps its default once the reply ends, rounded', (tester) async {
      final (runtime, _) = await _pump(tester, 'root = Stack([Slider("v", "continuous", 0, 10, null, [3.33333])])');

      expect(runtime.fieldValue(null, 'v'), OpenUIValue.fromJson(const [3.333]));
      expect(find.text('3.333'), findsOneWidget);
    });

    testWidgets('draws a thumb for each end of a range, labelled', (tester) async {
      await _pump(tester, 'root = Stack([Slider("p", "discrete", 0, 100, 10, [20, 80], "Price")])');

      expect(find.byType(Slider), findsNWidgets(2));
      expect(tester.getSemantics(find.byType(Slider).first).label, startsWith('Price, minimum'));
      expect(tester.getSemantics(find.byType(Slider).last).label, startsWith('Price, maximum'));
    });

    testWidgets('snaps a drag to its step and writes it when the drag ends', (tester) async {
      final (runtime, _) = await _pump(tester, 'root = Stack([Slider("v", "continuous", 0, 10, 5)])');

      await tester.drag(find.byType(Slider), const Offset(130, 0));
      await tester.pump();

      expect(runtime.fieldValue(null, 'v'), anyOf(OpenUIValue.fromJson(const [5]), OpenUIValue.fromJson(const [10])));
    });

    test('bounds default to 0 and 100 and keep max above min', () {
      expect(openUISliderBounds(null, null), (lower: 0.0, upper: 100.0));
      expect(openUISliderBounds(5, 5), (lower: 5.0, upper: 6.0));
      expect(openUISliderBounds(double.nan, 1e20), (lower: 0.0, upper: 1e15));
    });

    test('a step larger than the range or not positive is dropped; discrete steps by 1', () {
      expect(openUISliderStep(20, discrete: false, span: 10), isNull);
      expect(openUISliderStep(-1, discrete: false, span: 10), isNull);
      expect(openUISliderStep(null, discrete: true, span: 10), 1);
      expect(openUISliderStep(2, discrete: false, span: 10), 2);
    });

    test('values are clamped, ordered, and at most two', () {
      expect(openUISliderValues(OpenUIValue.fromJson(const [80, 20, 50]), 0, 100), [20, 80]);
      expect(openUISliderValues(OpenUIValue.fromJson(const [-5]), 0, 100), [0]);
      expect(openUISliderValues(const OpenUIString('x'), 0, 100), [0]);
    });
  });

  group('DatePicker', () {
    testWidgets('writes the day picked as yyyy-MM-dd', (tester) async {
      final (runtime, _) = await _pump(tester, 'root = Stack([DatePicker("d")])');

      await tester.tap(find.text('Choose'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('OK'));
      await tester.pumpAndSettle();

      expect(runtime.fieldValue(null, 'd'), OpenUIString(openUIDateString(DateTime.now())));
    });

    testWidgets('a range shows its days and a picked end sets an unset start', (tester) async {
      final (runtime, _) = await _pump(tester, '''
root = Stack([DatePicker("r", "range", null, {from: "2026-01-02", to: "2026-01-05"}), DatePicker("e", "range")])
''');
      expect(find.text('2026-01-02'), findsOneWidget);
      expect(find.text('2026-01-05'), findsOneWidget);

      await tester.tap(find.text('Choose').last);
      await tester.pumpAndSettle();
      await tester.tap(find.text('OK'));
      await tester.pumpAndSettle();

      final today = OpenUIString(openUIDateString(DateTime.now()));
      expect(runtime.fieldValue(null, 'e'), OpenUIObject({'to': today, 'from': today}));
    });

    testWidgets('a range starting after the last pickable day opens its end picker', (tester) async {
      await _pump(tester, '''
root = Stack([DatePicker("r", "range", null, {from: "2300-01-01"})])
''');

      await tester.tap(find.text('Choose').last);
      await tester.pumpAndSettle();

      expect(tester.takeException(), isNull);
      expect(find.text('OK'), findsOneWidget);
    });

    test('reads the day a string starts with, and no impossible day', () {
      expect(openUIParseDate('2026-02-03T10:00:00Z'), DateTime(2026, 2, 3));
      expect(openUIParseDate('2026-02-03 10:00'), DateTime(2026, 2, 3));
      expect(openUIParseDate('2026-02-03garbage'), isNull);
      expect(openUIParseDate('2026-02-03-1'), isNull);
      expect(openUIParseDate('2026-02-30'), isNull);
      expect(openUIParseDate('0005-03-01'), isNull);
      expect(openUIParseDate('03/02/2026'), isNull);
      expect(openUIDateString(DateTime(7, 1, 9)), '0007-01-09');
    });
  });

  group('buttons', () {
    testWidgets('variants map to core button styles and types', (tester) async {
      await _pump(tester, '''
root = Stack([Button("P"), Button("S", null, "secondary"), Button("T", null, "tertiary"), Button("D", null, "primary", "destructive", "large")])
''');
      StreamButtonProps props(String label) =>
          tester.widget<StreamButton>(find.widgetWithText(StreamButton, label)).props;

      expect(
        (props('P').style, props('P').type, props('P').size),
        (StreamButtonStyle.primary, StreamButtonType.solid, StreamButtonSize.medium),
      );
      expect((props('S').style, props('S').type), (StreamButtonStyle.secondary, StreamButtonType.outline));
      expect((props('T').style, props('T').type), (StreamButtonStyle.secondary, StreamButtonType.ghost));
      expect((props('D').style, props('D').size), (StreamButtonStyle.destructive, StreamButtonSize.large));
    });

    testWidgets('a button without an action sends its label to the assistant', (tester) async {
      final (_, events) = await _pump(tester, 'root = Stack([Button("Hello")])');

      await tester.tap(find.text('Hello'));
      await tester.pump();

      expect(events.single.type, OpenUIActionEvent.continueConversation);
      expect(events.single.message, 'Hello');
    });

    testWidgets('Buttons in a row go to a column when they do not fit', (tester) async {
      await _pump(tester, '''
root = Stack([Buttons([Button("A very long first button label here"), Button("A very long second button label here")])])
''');

      expect(
        tester.getTopLeft(find.text('A very long second button label here')).dy,
        greaterThan(tester.getTopLeft(find.text('A very long first button label here')).dy),
      );
    });

    testWidgets('an IconButton reads as its name and runs its action labelled with it', (tester) async {
      final (_, events) = await _pump(tester, 'root = Stack([IconButton("Refresh", Icon("refresh"))])');

      expect(find.bySemanticsLabel('Refresh'), findsOneWidget);
      await tester.tap(find.byType(StreamButton));
      await tester.pump();

      expect(events.single.label, 'Refresh');
    });

    testWidgets('an IconButton in a card keeps its own width, at the start', (tester) async {
      await _pump(tester, 'root = Card([IconButton("Refresh", Icon("refresh"))])');

      final button = find.byType(StreamButton);
      expect(tester.getSize(button).width, lessThan(100));
      expect(tester.getTopLeft(button).dx, lessThan(tester.getSize(find.byType(OpenUIView)).width / 2));
    });
  });

  group('IconButton shape', () {
    OutlinedBorder? shapeOf(WidgetTester tester) =>
        tester.widget<ElevatedButton>(find.byType(ElevatedButton)).style!.shape!.resolve({});

    testWidgets('circle draws a circle', (tester) async {
      await _pump(
        tester,
        'root = Stack([IconButton("Refresh", Icon("refresh"), null, "secondary", "medium", "circle")])',
      );

      expect(shapeOf(tester), const CircleBorder());
    });

    for (final shape in ['', ', null, "secondary", "medium", "square"']) {
      testWidgets('${shape.isEmpty ? 'no shape' : 'square'} draws a square with the theme small corner radius', (
        tester,
      ) async {
        final runtime = testRuntime(library: _library);
        addTearDown(runtime.dispose);
        await pumpOpenUI(
          tester,
          runtime,
          program: 'root = Stack([IconButton("Refresh", Icon("refresh")$shape)])',
          library: _library,
          theme: OpenUIThemeData(smallCornerRadius: 3),
        );

        expect(shapeOf(tester), const RoundedSuperellipseBorder(borderRadius: BorderRadius.all(Radius.circular(3))));
      });
    }
  });

  testWidgets('an IconButton in a form never checks it', (tester) async {
    final (_, events) = await _pump(tester, '''
root = Stack([Form("f", Buttons([IconButton("Go", Icon("send"))]), [FormControl("N", Input("n", "", "text", {required: true}))])])
''');

    await tester.tap(find.byType(StreamButton));
    await tester.pump();

    expect(events.single.label, 'Go');
    expect(find.text('This field is required'), findsNothing);
  });

  testWidgets('Chips keep their default once the reply ends', (tester) async {
    const program = 'root = Stack([Chips("t", "multiple", [ChipItem("a", "A"), ChipItem("b", "B")], null, ["b"])])';
    final (runtime, _) = await _pump(tester, program, isStreaming: true);
    expect(runtime.fieldValue(null, 't'), isNull);

    runtime.update(program, isStreaming: false);
    await pumpOpenUI(tester, runtime, library: _library);
    await tester.pump();

    expect(runtime.fieldValue(null, 't'), OpenUIValue.fromJson(const ['b']));
  });

  group('fields in their forms', () {
    testWidgets('a required password bound to a variable submits once typed', (tester) async {
      final (_, events) = await _pump(tester, r'''
$pw = ""
root = Stack([Form("f", Buttons([Button("Go")]), [FormControl("P", Input("pw", "", "password", {required: true}, $pw))])])
''');

      await tester.enterText(find.byType(TextField), 'secret');
      await tester.tap(find.text('Go'));
      await tester.pump();

      expect(events, hasLength(1));
    });

    testWidgets('a field that replaces one of the same name stays checked', (tester) async {
      final (_, events) = await _pump(tester, '''
root = Stack([Form("f", Buttons([Button("Go")]), [Tabs([TabItem("a", "A", [FormControl("X", Input("x", "", "text", {required: true}))]), TabItem("b", "B", [FormControl("Y", Input("x", "", "text", {required: true}))])])])])
''');

      await tester.tap(find.text('B'));
      await tester.pump();
      await tester.tap(find.text('Go'));
      await tester.pump();

      expect(events, isEmpty);
      expect(find.text('This field is required'), findsOneWidget);
    });

    testWidgets('a field on screen is checked with its own rules, not those of a hidden one of its name', (
      tester,
    ) async {
      final (_, events) = await _pump(tester, '''
root = Stack([Form("f", Buttons([Button("Go")]), [Tabs([TabItem("a", "A", [FormControl("X", Input("x", "", "text", {required: true}))]), TabItem("b", "B", [FormControl("Y", Input("x", "", "text", {minLength: 5}))])])])])
''');

      await tester.tap(find.text('Go'));
      await tester.pump();

      expect(events, isEmpty);
    });

    const literalField = '''
root = Stack([Form("f", Buttons([Button("Go")]), [FormControl("N", Input("n", "", "text", {required: true}, "Ann"))])])
''';

    testWidgets('a field shows its literal value', (tester) async {
      await _pump(tester, literalField);

      expect(tester.widget<EditableText>(find.byType(EditableText)).controller.text, 'Ann');
    });

    testWidgets('a required field passes with its literal value, which the form does not send', (tester) async {
      final (_, events) = await _pump(tester, literalField);

      await tester.tap(find.text('Go'));
      await tester.pump();

      final form = events.single.formState['f'];
      expect(form is OpenUIObject ? form.fields['n'] : null, isNull);
    });

    testWidgets('a field with a literal value sends what the person edits it to', (tester) async {
      final (_, events) = await _pump(tester, literalField);

      await tester.enterText(find.byType(TextField), 'Bob');
      await tester.tap(find.text('Go'));
      await tester.pump();

      final edited = events.single.formState['f']! as OpenUIObject;
      expect((edited.fields['n']! as OpenUIObject).fields['value'], const OpenUIString('Bob'));
    });

    testWidgets('a literal value is not kept for a Select or a DatePicker until it is changed', (tester) async {
      final (runtime, _) = await _pump(tester, '''
root = Stack([Form("f", Buttons([Button("Go")]), [Select("s", [SelectItem("a", "A")], null, null, "a"), DatePicker("d", "single", null, "2026-02-03")])])
''');

      expect(runtime.fieldValue('f', 's'), isNull);
      expect(runtime.fieldValue('f', 'd'), isNull);
    });

    testWidgets('a single choice with a default can be cleared', (tester) async {
      await _pump(tester, 'root = Stack([Chips("c", "single", [ChipItem("a", "A")], null, "a")])');
      expect(find.byIcon(StreamTheme.light().icons.checkmark), findsOneWidget);

      await tester.tap(find.text('A'));
      await tester.pump();

      expect(find.byIcon(StreamTheme.light().icons.checkmark), findsNothing);
    });

    testWidgets('a stepped slider moves by one step from assistive technologies', (tester) async {
      await _pump(tester, 'root = Stack([Slider("v", "continuous", 0, 100, 25)])');

      expect(tester.widget<Slider>(find.byType(Slider)).divisions, 4);
    });
  });

  group('host themes', () {
    const program = '''
root = Stack([CheckBoxGroup("o", [CheckBoxItem("A", "", "a", true), CheckBoxItem("B", "", "b")]), SwitchGroup("s", [SwitchItem("Wifi", "", "wifi", true)]), Input("t", "Type")])
''';

    Future<void> pumpIn(WidgetTester tester, Widget Function(Widget view) host) async {
      final runtime = testRuntime(library: _library);
      addTearDown(runtime.dispose);
      runtime.update(program, isStreaming: false);
      await tester.pumpWidget(host(OpenUIView(runtime: runtime, library: _library)));
      await tester.pump();
      await tester.pump();
    }

    testWidgets('a Material 2 app draws its checkboxes as Material 3 does', (tester) async {
      await pumpIn(
        tester,
        (view) => MaterialApp(
          theme: ThemeData(useMaterial3: false, extensions: [StreamTheme.light()]),
          home: Material(child: view),
        ),
      );

      expect(tester.takeException(), isNull);
      expect(Theme.of(tester.element(find.byType(StreamCheckbox).first)).useMaterial3, isTrue);
      expect(tester.widgetList<StreamCheckbox>(find.byType(StreamCheckbox)).map((box) => box.props.value), [
        true,
        false,
      ]);
    });

    testWidgets('a host without a Material draws fields, switches and checkboxes', (tester) async {
      await pumpIn(
        tester,
        (view) => MaterialApp(
          theme: ThemeData(useMaterial3: false, extensions: [StreamTheme.light()]),
          home: view,
        ),
      );

      expect(tester.takeException(), isNull);
      expect(find.byType(TextField), findsOneWidget);
      expect(find.byType(StreamSwitch), findsOneWidget);
      expect(find.byType(StreamCheckbox), findsNWidgets(2));
    });
  });

  group('sizes', () {
    testWidgets('a select box grows with the text size', (tester) async {
      final runtime = testRuntime(library: _library);
      addTearDown(runtime.dispose);
      runtime.update('root = Stack([Select("s", [SelectItem("a", "A")])])', isStreaming: false);
      Future<double> heightAt(double scale) async {
        await tester.pumpWidget(
          MediaQuery(
            data: MediaQueryData(textScaler: TextScaler.linear(scale)),
            child: testApp(OpenUIView(runtime: runtime, library: _library)),
          ),
        );
        return tester.getSize(find.byType(StreamTextInput)).height;
      }

      expect(await heightAt(2), greaterThan(await heightAt(1)));
    });
  });
}
