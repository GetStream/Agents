import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents_openui/src/core/openui_node.dart';
import 'package:stream_agents_openui/src/core/openui_runtime.dart';
import 'package:stream_agents_openui/src/library/components/openui_form.dart';
import 'package:stream_agents_openui/src/library/openui_component_scope.dart';
import 'package:stream_agents_openui/src/library/openui_translations.dart';
import 'package:stream_agents_openui/src/library/support/openui_actions.dart';
import 'package:stream_agents_openui/src/library/support/openui_form_fields.dart';
import 'package:stream_agents_openui/src/library/support/openui_pickers.dart';
import 'package:stream_agents_openui/src/library/support/openui_support.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';
import 'package:stream_core_flutter/core.dart';

/// The state of the field [scope] draws, of the type [componentType]: bound
/// to the `$variable` its `value` names, or kept under its `name` in the form
/// it is in.
///
/// With [listen] `false`, for a read in a callback instead of a build, the
/// caller isn't rebuilt when the view or form scope changes.
///
/// Internal to the package.
@internal
StateField openUIFieldState(
  BuildContext context,
  OpenUIComponentScope scope,
  String componentType, {
  bool isSecret = false,
  bool listen = true,
}) {
  final view = listen ? OpenUIViewScope.of(context) : context.getInheritedWidgetOfExactType<OpenUIViewScope>()!;
  final form = listen ? OpenUIFormScope.maybeOf(context) : context.getInheritedWidgetOfExactType<OpenUIFormScope>();
  return view.runtime.stateField(
    scope.text('name') ?? '',
    binding: scope.prop('value'),
    formName: form?.formName,
    componentType: componentType,
    isSecret: isSecret,
  );
}

/// Keeps [value] as the field [name]'s value, of the type [componentType], in
/// the form [context] is in, unless it already has one.
///
/// Internal to the package.
@internal
void saveOpenUIDefault(BuildContext context, String name, String componentType, OpenUIValue? value) {
  if (value == null) return;
  final runtime = context.getInheritedWidgetOfExactType<OpenUIViewScope>()!.runtime;
  final formName = context.getInheritedWidgetOfExactType<OpenUIFormScope>()?.formName;
  if (runtime.isStreaming || runtime.fieldValue(formName, name) != null) return;
  runtime.setFieldValue(formName, name, value, componentType: componentType);
}

/// Keeps [value], what the field [scope] draws shows by default, as its value,
/// as [saveOpenUIDefault] does.
///
/// A field bound to a `$variable` shows its default without writing it: the
/// variable stays unset until the person changes the field, so its actions
/// and its required check read the variable, not the default shown.
///
/// Internal to the package.
@internal
void saveOpenUIFieldDefault(
  BuildContext context,
  OpenUIComponentScope scope,
  String componentType,
  OpenUIValue? value,
) {
  if (value == null) return;
  if (openUIFieldState(context, scope, componentType, listen: false).isBound) return;
  saveOpenUIDefault(context, scope.text('name') ?? '', componentType, value);
}

/// Checks the field [scope] draws now, when it is in a form and has rules.
///
/// Internal to the package.
@internal
void validateOpenUIField(BuildContext context, OpenUIComponentScope scope) {
  final rules = scope.prop('rules');
  if (rules == null || rules is OpenUINull) return;
  // A password is never bound, so it is checked with what was typed.
  final password = openUIIsPasswordInput(scope.node);
  context.getInheritedWidgetOfExactType<OpenUIFormScope>()?.validation.validateField(
    scope.text('name') ?? '',
    rules,
    password ? null : scope.prop('value'),
  );
}

// A read-only text input that shows [text], or [hintText] without one, and
// calls [onTap] to choose it: how a Select and a DatePicker look like an Input.
class _PickerInput extends StatefulWidget {
  const _PickerInput({
    required this.text,
    required this.hintText,
    required this.hasError,
    this.trailing,
    required this.onTap,
    this.labelText,
    this.small = false,
  });

  final String text;
  final String hintText;
  final String? labelText;
  final bool hasError;
  final bool small;
  final Widget? trailing;
  final VoidCallback? onTap;

  @override
  State<_PickerInput> createState() => _PickerInputState();
}

class _PickerInputState extends State<_PickerInput> {
  late final _controller = TextEditingController(text: widget.text);

  @override
  void didUpdateWidget(_PickerInput oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (_controller.text != widget.text) _controller.text = widget.text;
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final theme = OpenUIViewScope.of(context).theme;
    return StreamTextInput(
      controller: _controller,
      readOnly: true,
      enabled: widget.onTap != null,
      labelText: widget.labelText,
      hintText: widget.hintText,
      trailing: widget.trailing,
      helperState: widget.hasError ? StreamHelperState.error : null,
      style: widget.small ? StreamTextInputStyle(textStyle: theme.bodySmall) : null,
      onTap: widget.onTap,
    );
  }
}

FormValidationError? _errorOf(BuildContext context, OpenUIComponentScope scope) =>
    OpenUIFormScope.maybeOf(context)?.validation.errorOf(scope.text('name') ?? '');

/// Builds an `Input`: a one-line text field with its `placeholder`, of the
/// `type` `text`, `email`, `url`, `number` or `password`.
///
/// It shows and writes the field's value (see the `Form`), checks its
/// `rules` when it loses focus and hides its error while it is edited. A
/// password is obscured and kept out of what an action sends. It can't be
/// edited while the reply streams.
///
/// Internal to the package.
@internal
Widget buildOpenUIInput(BuildContext context, OpenUIComponentScope scope) =>
    _OpenUITextField(scope: scope, multiline: false);

/// Builds a `TextArea`: a text field of at least `rows` lines (2 to 100, 3 by
/// default) with its `placeholder`, which works as an `Input` does.
///
/// Internal to the package.
@internal
Widget buildOpenUITextArea(BuildContext context, OpenUIComponentScope scope) =>
    _OpenUITextField(scope: scope, multiline: true);

class _OpenUITextField extends StatefulWidget {
  const _OpenUITextField({required this.scope, required this.multiline});

  final OpenUIComponentScope scope;
  final bool multiline;

  @override
  State<_OpenUITextField> createState() => _OpenUITextFieldState();
}

class _OpenUITextFieldState extends State<_OpenUITextField> {
  final _controller = TextEditingController();
  final _focus = FocusNode();
  bool _syncScheduled = false;

  bool get _isPassword => openUIIsPasswordInput(widget.scope.node);

  String get _name => widget.scope.text('name') ?? '';

  bool _filled = false;

  @override
  void initState() {
    super.initState();
    _focus.addListener(_focusChanged);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_filled) return;
    _filled = true;
    // The field's value is there from the first frame, instead of the
    // placeholder showing for one frame.
    final value = _field(context).value;
    if (!JS.isNullish(value)) _controller.text = JS.stringOf(value);
  }

  @override
  void dispose() {
    _focus.dispose();
    _controller.dispose();
    super.dispose();
  }

  // Whether the field had the focus when its focus node last notified: the
  // node also notifies when the field is enabled or disabled, which isn't the
  // person entering or leaving it.
  bool _hadFocus = false;

  void _focusChanged() {
    if (!mounted || _focus.hasFocus == _hadFocus) return;
    _hadFocus = _focus.hasFocus;
    final validation = context.getInheritedWidgetOfExactType<OpenUIFormScope>()?.validation;
    if (_focus.hasFocus) {
      validation?.clearError(_name);
    } else if (!widget.scope.isStreaming) {
      // A reply that streams again disables the field and takes its focus, which
      // isn't the person leaving it.
      validateOpenUIField(context, widget.scope);
    }
  }

  StateField _field(BuildContext context, {bool listen = true}) => openUIFieldState(
    context,
    widget.scope,
    widget.multiline ? 'TextArea' : 'Input',
    isSecret: _isPassword,
    listen: listen,
  );

  // Shows [text], the field's value, once this frame is built, unless it
  // shows it already.
  void _show(String text) {
    if (_controller.text == text || _syncScheduled) return;
    _syncScheduled = true;
    SchedulerBinding.instance.addPostFrameCallback((_) {
      _syncScheduled = false;
      if (!mounted) return;
      final current = _field(context, listen: false).value;
      final latest = JS.isNullish(current) ? '' : JS.stringOf(current);
      if (_controller.text != latest) {
        _controller.value = TextEditingValue(
          text: latest,
          selection: TextSelection.collapsed(offset: latest.length),
        );
      }
    });
  }

  void _changed(String text) {
    _field(context, listen: false).set(OpenUIString(text));
    context.getInheritedWidgetOfExactType<OpenUIFormScope>()?.validation.clearError(_name);
  }

  @override
  Widget build(BuildContext context) {
    final scope = widget.scope;
    final type = scope.string('type') ?? 'text';
    final placeholder = scope.text('placeholder');
    final enabled = !scope.isStreaming;
    final hasError = _errorOf(context, scope) != null;
    final plain = type == 'email' || type == 'url';
    final keyboard = widget.multiline
        ? TextInputType.multiline
        : switch (type) {
            'email' => TextInputType.emailAddress,
            'number' => const TextInputType.numberWithOptions(decimal: true, signed: true),
            'url' => TextInputType.url,
            _ => TextInputType.text,
          };
    final rows = switch (scope.number('rows')) {
      final rows? => rows.clamp(2, 100).toInt(),
      null => 3,
    };
    return OpenUIFieldHost(
      name: _name,
      rules: scope.prop('rules'),
      // A password is never bound, so it is checked with what was typed.
      binding: _isPassword ? null : scope.prop('value'),
      isStreaming: scope.isStreaming,
      child: scope.watchState((context) {
        final value = _field(context).value;
        _show(JS.isNullish(value) ? '' : JS.stringOf(value));
        if (_isPassword) return _password(context, placeholder, enabled, hasError);
        return StreamTextInput(
          controller: _controller,
          focusNode: _focus,
          enabled: enabled,
          hintText: placeholder,
          helperState: hasError ? StreamHelperState.error : null,
          keyboardType: keyboard,
          autocorrect: !plain,
          textCapitalization: plain ? TextCapitalization.none : TextCapitalization.sentences,
          minLines: widget.multiline ? rows : null,
          maxLines: widget.multiline ? null : 1,
          onChanged: _changed,
        );
      }),
    );
  }

  // Core's text input can't obscure what is typed, so a password is a text
  // field drawn as core draws its text input from its theme.
  Widget _password(BuildContext context, String? placeholder, bool enabled, bool hasError) {
    final colors = context.streamColorScheme;
    final spacing = context.streamSpacing;
    final style = context.streamTextInputTheme.style;
    final radius = (style?.borderRadius ?? BorderRadius.all(context.streamRadius.lg)).resolve(
      Directionality.of(context),
    );
    OutlineInputBorder outline(BorderSide? side, BorderSide fallback) {
      return OutlineInputBorder(borderRadius: radius, borderSide: side ?? fallback);
    }

    final border = outline(style?.border, BorderSide(color: colors.borderDefault));
    final errorBorder = outline(style?.errorBorder, BorderSide(color: colors.borderError));
    final focusBorder = outline(style?.focusBorder, BorderSide(color: colors.borderActive));
    final shown = hasError ? errorBorder : border;
    final textStyle = WidgetStateProperty.resolveAs<TextStyle?>(style?.textStyle, const {});
    final hintStyle =
        WidgetStateProperty.resolveAs<TextStyle?>(style?.hintStyle, const {}) ??
        context.streamTextTheme.bodyDefault.copyWith(color: colors.textTertiary);
    return Material(
      type: MaterialType.transparency,
      child: TextField(
        controller: _controller,
        focusNode: _focus,
        enabled: enabled,
        obscureText: true,
        autocorrect: false,
        enableSuggestions: false,
        keyboardType: TextInputType.visiblePassword,
        textInputAction: TextInputAction.done,
        cursorColor: hasError
            ? style?.cursorErrorColor ?? colors.accentError
            : style?.cursorColor ?? colors.accentPrimary,
        cursorWidth: style?.cursorWidth ?? 2,
        cursorHeight: style?.cursorHeight,
        cursorRadius: style?.cursorRadius,
        style: textStyle ?? context.streamTextTheme.bodyDefault.copyWith(color: colors.textPrimary),
        onChanged: _changed,
        decoration: InputDecoration(
          hintText: placeholder,
          hintStyle: hintStyle,
          filled: style?.fillColor != null,
          fillColor: style?.fillColor,
          isDense: true,
          // The input draws its border around its padding, which an outline
          // border does inside it, so the padding grows by the border's width.
          contentPadding:
              (style?.contentPadding ?? EdgeInsets.symmetric(vertical: spacing.sm, horizontal: spacing.md)).resolve(
                Directionality.of(context),
              ) +
              EdgeInsets.all(border.borderSide.width),
          border: shown,
          enabledBorder: shown,
          focusedBorder: hasError ? errorBorder : focusBorder,
          disabledBorder: shown,
        ),
      ),
    );
  }
}

/// Builds a `Select`: the label of its chosen `items` option, or its
/// `placeholder`, that opens a sheet of the options to choose from; `size`
/// `small` draws it smaller.
///
/// An option without a `value` is left out, and one without a `label` shows
/// its value. Choosing an option writes its value and checks the field's
/// `rules`. It can't be changed while the reply streams.
///
/// Internal to the package.
@internal
Widget buildOpenUISelect(BuildContext context, OpenUIComponentScope scope) {
  final options = [
    for (final child in scope.children('items'))
      if (scope.scopeOf(child) case final item)
        if (item.text('value') case final value? when value.isNotEmpty) (value, item.text('label') ?? value),
  ];
  final hasError = _errorOf(context, scope) != null;
  return OpenUIFieldHost(
    name: scope.text('name') ?? '',
    rules: scope.prop('rules'),
    binding: scope.prop('value'),
    isStreaming: scope.isStreaming,
    child: scope.watchState((context) {
      final field = openUIFieldState(context, scope, 'Select');
      final selected = JS.isNullish(field.value) ? null : JS.stringOf(field.value);
      final label = options.where((option) => option.$1 == selected).firstOrNull?.$2;
      return _PickerInput(
        text: label ?? '',
        hintText: scope.text('placeholder') ?? OpenUITranslations.of(context).selectPlaceholder,
        hasError: hasError,
        small: scope.string('size') == 'small',
        trailing: Icon(context.streamIcons.chevronDown),
        onTap: scope.isStreaming
            ? null
            : () async {
                final value = await pickOpenUIOption(context, options: options, selected: selected);
                if (value == null || !context.mounted) return;
                openUIFieldState(context, scope, 'Select', listen: false).set(OpenUIString(value));
                validateOpenUIField(context, scope);
              },
      );
    }),
  );
}

/// Builds a `DatePicker`: a day the person picks, written `yyyy-MM-dd`, or
/// when its `mode` is `range` a `{from, to}` pair of days.
///
/// A range's end is never before its start: a start after the end moves the
/// end to it, and an end picked first sets the start too. Each pick checks
/// the field's `rules`. It can't be changed while the reply streams.
///
/// Internal to the package.
@internal
Widget buildOpenUIDatePicker(BuildContext context, OpenUIComponentScope scope) {
  final theme = OpenUIViewScope.of(context).theme;
  final range = scope.string('mode') == 'range';
  final hasError = _errorOf(context, scope) != null;
  return OpenUIFieldHost(
    name: scope.text('name') ?? '',
    rules: scope.prop('rules'),
    binding: scope.prop('value'),
    isStreaming: scope.isStreaming,
    child: scope.watchState((context) {
      final value = openUIFieldState(context, scope, 'DatePicker').value;
      void write(OpenUIValue next) {
        openUIFieldState(context, scope, 'DatePicker', listen: false).set(next);
        validateOpenUIField(context, scope);
      }

      Widget row(String title, DateTime? date, ValueChanged<DateTime> onPick, {DateTime? first}) {
        return _PickerInput(
          labelText: range ? title : null,
          text: date == null ? '' : openUIDateString(date),
          hintText: OpenUITranslations.of(context).chooseDate,
          hasError: hasError,
          onTap: scope.isStreaming
              ? null
              : () async {
                  final picked = await pickOpenUIDate(context, initial: date ?? first, first: first);
                  if (picked != null && context.mounted) onPick(picked);
                },
        );
      }

      final Widget content;
      if (range) {
        final fields = value is OpenUIObject ? value.fields : const <String, OpenUIValue>{};
        DateTime? dayOf(String key) => openUIParseDate(fields[key] is OpenUIString ? JS.stringOf(fields[key]) : null);
        final from = dayOf('from');
        final to = dayOf('to');
        content = Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: theme.sSpacing,
          children: [
            row(OpenUITranslations.of(context).dateFrom, from, (date) {
              write(
                OpenUIObject({
                  ...fields,
                  'from': OpenUIString(openUIDateString(date)),
                  if (to != null && to.isBefore(date)) 'to': OpenUIString(openUIDateString(date)),
                }),
              );
            }),
            row(OpenUITranslations.of(context).dateTo, to, first: from, (date) {
              write(
                OpenUIObject({
                  ...fields,
                  'to': OpenUIString(openUIDateString(date)),
                  if (from == null) 'from': OpenUIString(openUIDateString(date)),
                }),
              );
            }),
          ],
        );
      } else {
        final date = openUIParseDate(value is OpenUIString ? value.value : null);
        content = row(OpenUITranslations.of(context).date, date, (date) => write(OpenUIString(openUIDateString(date))));
      }
      return content;
    }),
  );
}

/// Builds a `Slider`: a number from `min` (0 by default) to `max` (100 by
/// default, at least `min` + 1), or a range of two when its value or
/// `defaultValue` holds two, with its `label` and the value shown above.
///
/// Values snap to `step`, or to whole numbers when its `variant` is
/// `discrete`, and are kept as a list, rounded to three decimals, when a drag
/// ends; each change checks the field's `rules`. Once the reply ends, the
/// `defaultValue` (or `min`) is kept as the field's value when it has none.
/// It can't be moved while the reply streams.
///
/// Internal to the package.
@internal
Widget buildOpenUISlider(BuildContext context, OpenUIComponentScope scope) => _OpenUISlider(scope: scope);

/// The bounds a slider's [minimum] and [maximum] give.
///
/// Internal to the package.
@internal
({double lower, double upper}) openUISliderBounds(double? minimum, double? maximum) {
  const limit = 1e15;
  double? bounded(double? value) => value != null && value.isFinite ? value.clamp(-limit, limit) : null;
  final lower = bounded(minimum) ?? 0;
  return (lower: lower, upper: math.max(bounded(maximum) ?? 100, lower + 1));
}

/// The step a slider's values snap to, or `null` for none.
///
/// Internal to the package.
@internal
double? openUISliderStep(double? step, {required bool discrete, required double span}) {
  if (step != null && step.isFinite && step > 0) return step <= span ? step : null;
  return discrete && span >= 1 ? 1 : null;
}

/// The values [value], a slider's state, holds within [lower] and [upper]:
/// one, or two in order; [lower] when it holds none.
///
/// Internal to the package.
@internal
List<double> openUISliderValues(OpenUIValue? value, double lower, double upper) {
  final numbers = switch (value) {
    OpenUINumber(:final value) => [value],
    OpenUIString() => [JS.toNumber(value)],
    OpenUIArray(:final items) => [for (final item in items.take(2)) JS.toNumber(item)],
    _ => const <double>[],
  }.where((number) => number.isFinite).map((number) => number.clamp(lower, upper)).toList();
  if (numbers.isEmpty) return [lower];
  if (numbers.length == 2 && numbers[0] > numbers[1]) return [numbers[1], numbers[0]];
  return numbers;
}

/// [values], a slider's values, as its state keeps them.
///
/// Internal to the package.
@internal
OpenUIValue openUISliderStored(List<double> values) =>
    OpenUIArray([for (final value in values) OpenUINumber((value * 1000).roundToDouble() / 1000)]);

class _OpenUISlider extends StatefulWidget {
  const _OpenUISlider({required this.scope});

  final OpenUIComponentScope scope;

  @override
  State<_OpenUISlider> createState() => _OpenUISliderState();
}

class _OpenUISliderState extends State<_OpenUISlider> {
  List<double>? _draft;

  @override
  Widget build(BuildContext context) {
    final scope = widget.scope;
    final theme = OpenUIViewScope.of(context).theme;
    final colors = theme;
    final styles = theme;
    final bounds = openUISliderBounds(scope.number('min'), scope.number('max'));
    final step = openUISliderStep(
      scope.number('step'),
      discrete: scope.string('variant') == 'discrete',
      span: bounds.upper - bounds.lower,
    );
    final name = scope.text('name') ?? '';
    final label = scope.text('label') ?? name;
    final steps = step == null ? null : (bounds.upper - bounds.lower) / step;
    final divisions = steps != null && steps <= 1000 && (steps - steps.roundToDouble()).abs() < 1e-9
        ? steps.round()
        : null;
    return scope.watchState((context) {
      final field = openUIFieldState(context, scope, 'Slider');
      final stored = openUISliderValues(
        JS.isNullish(field.value) ? scope.prop('defaultValue') : field.value,
        bounds.lower,
        bounds.upper,
      );
      final values = _draft ?? stored;
      void commit(List<double> next) {
        setState(() => _draft = null);
        openUIFieldState(context, scope, 'Slider', listen: false).set(openUISliderStored(next));
        validateOpenUIField(context, scope);
      }

      Widget thumb(int index) {
        double snap(double value) {
          if (step == null) return value;
          final snapped = bounds.lower + ((value - bounds.lower) / step).roundToDouble() * step;
          return snapped.clamp(bounds.lower, bounds.upper);
        }

        List<double> setting(double value) {
          final next = [...values];
          if (next.length == 2) {
            next[index] = index == 0 ? math.min(value, next[1]) : math.max(value, next[0]);
          } else {
            next[index] = value;
          }
          return next;
        }

        final thumbLabel = values.length == 2
            ? (index == 0
                  ? OpenUITranslations.of(context).sliderLower(label)
                  : OpenUITranslations.of(context).sliderUpper(label))
            : label;
        return Semantics(
          container: true,
          label: thumbLabel,
          child: Slider(
            value: values[index],
            min: bounds.lower,
            max: bounds.upper,
            // Steps that fit the range a whole number of times, and at most
            // 1000, are the slider's divisions, so the keyboard and assistive
            // technologies move by one step.
            divisions: divisions,
            onChanged: scope.isStreaming ? null : (value) => setState(() => _draft = setting(snap(value))),
            onChangeEnd: scope.isStreaming ? null : (value) => commit(setting(snap(value))),
            semanticFormatterCallback: (value) => JS.numberToString(snap(value)),
          ),
        );
      }

      Text number(double value, TextStyle style) =>
          Text(JS.numberToString(value), style: style.copyWith(fontFeatures: const [FontFeature.tabularFigures()]));
      return OpenUIFieldHost(
        name: name,
        rules: scope.prop('rules'),
        binding: scope.prop('value'),
        isStreaming: scope.isStreaming,
        saveDefault: () => saveOpenUIFieldDefault(context, scope, 'Slider', openUISliderStored(stored)),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: theme.xsSpacing,
          children: [
            ExcludeSemantics(
              child: Row(
                spacing: theme.sSpacing,
                children: [
                  Expanded(
                    child: Text(label, style: styles.bodySmall.copyWith(color: colors.secondaryText)),
                  ),
                  Text(
                    values.map(JS.numberToString).join(' – '),
                    style: styles.bodySmall.copyWith(
                      fontWeight: FontWeight.w600,
                      color: colors.text,
                      fontFeatures: const [FontFeature.tabularFigures()],
                    ),
                  ),
                ],
              ),
            ),
            Material(
              type: MaterialType.transparency,
              child: SliderTheme(
                data: SliderThemeData(
                  activeTrackColor: colors.accent,
                  inactiveTrackColor: colors.border,
                  thumbColor: colors.accent,
                  overlayColor: colors.accent.withValues(alpha: openUIHighlightAlpha),
                  disabledActiveTrackColor: colors.tertiaryText,
                  disabledInactiveTrackColor: colors.border,
                  disabledThumbColor: colors.tertiaryText,
                ),
                child: Column(children: [for (var index = 0; index < values.length; index++) thumb(index)]),
              ),
            ),
            ExcludeSemantics(
              child: Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  number(bounds.lower, styles.caption.copyWith(color: colors.tertiaryText)),
                  number(bounds.upper, styles.caption.copyWith(color: colors.tertiaryText)),
                ],
              ),
            ),
          ],
        ),
      );
    });
  }
}
