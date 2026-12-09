import 'dart:async';
import 'dart:ui' show SemanticsRole;

import 'package:flutter/foundation.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter/widgets.dart';
import 'package:stream_agents_openui/src/core/openui_node.dart';
import 'package:stream_agents_openui/src/core/openui_runtime.dart';
import 'package:stream_agents_openui/src/library/openui_component_scope.dart';
import 'package:stream_agents_openui/src/library/openui_resolved_theme.dart';
import 'package:stream_agents_openui/src/library/openui_translations.dart';
import 'package:stream_agents_openui/src/library/support/openui_form_fields.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';

/// Whether [action] checks the form it runs in first, as a primary button's
/// does: any but a plan whose steps neither talk to the assistant nor run a
/// mutation.
///
/// Internal to the package.
@internal
bool openUIActionChecksForm(OpenUIValue? action) {
  if (action case OpenUIObject(fields: {'steps': OpenUIArray(:final items)})) return items.any(_stepChecksForm);
  return true;
}

// Whether [step] of a plan talks to the assistant or runs a mutation.
bool _stepChecksForm(OpenUIValue step) {
  if (step is! OpenUIObject) return false;
  final type = step.fields['type'];
  if (type == const OpenUIString(ActionStepType.continueConversation)) return true;
  if (type != const OpenUIString(ActionStepType.run)) return false;
  return step.fields['refType'] == const OpenUIString('mutation');
}

/// Runs [action], the action of the control labelled [label] that [scope]
/// draws, unless the reply is still streaming.
///
/// The action runs in the form the control is in, if any.
///
/// Internal to the package.
@internal
void triggerOpenUIAction(
  BuildContext context,
  OpenUIComponentScope scope, {
  required String label,
  OpenUIValue? action,
}) {
  if (scope.isStreaming) return;
  final runtime = context.getInheritedWidgetOfExactType<OpenUIViewScope>()!.runtime;
  final formName = context.getInheritedWidgetOfExactType<OpenUIFormScope>()?.formName;
  unawaited(runtime.trigger(label: label, formName: formName, action: action));
}

/// The errors of the fields of one `Form`, and the rules they are checked
/// with.
///
/// A field registers its rules while it shows and the reply isn't streaming,
/// and its error shows under it once it is checked.
///
/// Internal to the package.
@internal
class OpenUIFormValidation extends ChangeNotifier {
  /// Creates the validation of the form [formName] of [runtime].
  OpenUIFormValidation(this.runtime, this.formName);

  /// The runtime the form's state is in.
  OpenUIRuntime runtime;

  /// The form's name, or `null` for a form without one.
  String? formName;

  /// Whether the form has left the tree, so its fields can no longer be
  /// checked.
  bool get isDisposed => _isDisposed;
  bool _isDisposed = false;

  @override
  void dispose() {
    _isDisposed = true;
    super.dispose();
  }

  final _fields = <String, (OpenUIValue?, OpenUIValue?, Object)>{};
  List<OpenUIFormField> _tree = const [];
  List<OpenUIRevealStep> _reveal = const [];
  Map<String, FormValidationError> _errors = const {};

  /// The fields of the form as the reply's component tree has them, which the
  /// form checks whether or not they are on screen, until a field that is on
  /// screen registers itself under the same name.
  ///
  /// Empty while the reply streams.
  // ignore: use_setters_to_change_properties
  void setFields(List<OpenUIFormField> fields) => _tree = fields;

  /// The error of the field [name], or `null` when it has none.
  FormValidationError? errorOf(String name) => _errors[name];

  /// Checks the field [name] with [rules] when the form is checked; [binding]
  /// is its `value` prop, so a field bound to a `$variable` is checked with
  /// the variable's value. [owner] is what registers it.
  void register(String name, OpenUIValue? rules, OpenUIValue? binding, Object owner) {
    _fields[name] = (rules, binding, owner);
  }

  /// Stops checking the field [name], unless another [owner] registered it
  /// since, such as a field of the same name that replaced it.
  void unregister(String name, Object owner) {
    if (identical(_fields[name]?.$3, owner)) _fields.remove(name);
  }

  /// Checks the field [name] with [rules] now and shows its error; returns
  /// whether it passes.
  bool validateField(String name, OpenUIValue? rules, OpenUIValue? binding) {
    final error = runtime.validate(formName, {name: rules}, bindings: {name: binding})[name];
    final errors = {..._errors}..remove(name);
    _setErrors(error == null ? errors : (errors..[name] = error));
    return error == null;
  }

  /// Checks every registered field and shows their errors; returns whether
  /// the form passes.
  ///
  /// When the first field that fails isn't on screen, the tabs, accordion
  /// items and sections that hold it are asked to show it, see [takeReveal].
  bool validateForm() {
    final rules = <String, OpenUIValue?>{
      for (final field in _tree)
        if (field.hasRules) field.name: field.rules,
    };
    final bindings = <String, OpenUIValue?>{
      for (final field in _tree)
        if (field.hasRules) field.name: field.binding,
    };
    // A field that is on screen is checked with its own rules.
    for (final MapEntry(:key, :value) in _fields.entries) {
      rules[key] = value.$1;
      bindings[key] = value.$2;
    }
    final errors = runtime.validate(formName, rules, bindings: bindings);
    _setErrors(errors);
    final first = _tree.where((field) => errors.containsKey(field.name)).firstOrNull;
    if (first != null && !_fields.containsKey(first.name) && first.chain.isNotEmpty) _requestReveal(first.chain);
    return errors.isEmpty;
  }

  // Asks the containers on [chain] to show their items, so the field's error
  // is on screen. A container that is built after the one around it, which
  // takes its item while it builds, finds its request when it is built.
  void _requestReveal(List<OpenUIRevealStep> chain) {
    _reveal = [...chain];
    notifyListeners();
    // What no container took, such as one that left the reply, is dropped.
    SchedulerBinding.instance.addPostFrameCallback((_) => _reveal = const []);
  }

  /// The `value` of the item of [container] a failed check asks to show, or
  /// `null` when there is none; asking again takes it away.
  String? takeReveal(ElementNode container) {
    final index = _reveal.indexWhere((step) => isSameOpenUINode(step.container, container));
    if (index < 0) return null;
    final step = _reveal[index];
    _reveal = [..._reveal]..removeAt(index);
    return step.item;
  }

  /// Hides the error of the field [name].
  void clearError(String name) {
    if (_errors.containsKey(name)) _setErrors({..._errors}..remove(name));
  }

  void _setErrors(Map<String, FormValidationError> errors) {
    if (mapEquals(errors, _errors)) return;
    _errors = Map.unmodifiable(errors);
    notifyListeners();
  }
}

/// The form a field is in: its name, under which the field's value is kept,
/// and its validation.
///
/// Internal to the package.
@internal
class OpenUIFormScope extends InheritedNotifier<OpenUIFormValidation> {
  /// Puts [child] in the form [validation] checks.
  const OpenUIFormScope({super.key, required OpenUIFormValidation validation, required super.child})
    : super(notifier: validation);

  /// The form's validation.
  OpenUIFormValidation get validation => notifier!;

  /// The form's name.
  String? get formName => notifier!.formName;

  /// The form around [context], or `null` when it is in none; [context]
  /// builds again when an error of the form changes.
  static OpenUIFormScope? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<OpenUIFormScope>();
}

/// The gap a layout's `gap` prop gives: a number (0 to 48), a spacing name
/// (`none`, `xs`, `s`, `m`, `l`, `xl`, `2xl`), or the medium spacing.
///
/// Internal to the package.
@internal
double openUIGap(OpenUIResolvedTheme theme, Object? value) {
  return switch (value) {
    num() when value.isFinite => value.toDouble().clamp(0.0, 48.0),
    'none' => 0,
    'xs' => theme.xsSpacing,
    's' => theme.sSpacing,
    'l' => theme.lSpacing,
    'xl' => theme.xlSpacing,
    '2xl' => theme.xxlSpacing,
    _ => theme.mSpacing,
  };
}

/// The widgets of [children], components of [scope]'s props, leaving out
/// those whose type the library doesn't draw.
///
/// A component defined by a statement keeps its widgets when one before it
/// arrives later.
///
/// Internal to the package.
@internal
List<Widget> openUIChildWidgets(BuildContext context, OpenUIComponentScope scope, List<OpenUIChild> children) {
  final library = OpenUIViewScope.of(context).library;
  return [
    for (final child in children)
      if (library[child.type] != null) KeyedSubtree(key: ValueKey(child.key), child: scope.build(child)),
  ];
}

/// [child] that runs [onTap] when tapped or activated from the keyboard, and
/// reads as a button; with no [onTap] it is disabled.
///
/// It dims while pressed.
///
/// Internal to the package.
@internal
class OpenUIPressable extends StatefulWidget {
  /// Creates the pressable [child].
  const OpenUIPressable({
    super.key,
    required this.onTap,
    required this.child,
    this.label,
    this.selected,
    this.checked,
    this.inMutuallyExclusiveGroup = false,
    this.role,
    this.hint,
  });

  /// What a tap runs, or `null` when it is disabled.
  final VoidCallback? onTap;

  /// What it shows.
  final Widget child;

  /// What it reads as, or `null` for what [child] reads as.
  final String? label;

  /// Whether it is selected, or `null` when it can't be.
  final bool? selected;

  /// Whether it is a checkbox or radio button that is checked, or `null` when
  /// it is neither.
  final bool? checked;

  /// Whether it is a radio button among others of which one is checked.
  final bool inMutuallyExclusiveGroup;

  /// What assistive technologies read it as, or `null` for a button.
  final SemanticsRole? role;

  /// What a tap does, as read to assistive technologies.
  final String? hint;

  @override
  State<OpenUIPressable> createState() => _OpenUIPressableState();
}

class _OpenUIPressableState extends State<OpenUIPressable> {
  bool _pressed = false;

  void _setPressed(bool pressed) {
    if (_pressed != pressed && mounted) setState(() => _pressed = pressed);
  }

  @override
  Widget build(BuildContext context) {
    final onTap = widget.onTap;
    return Semantics(
      button: true,
      enabled: onTap != null,
      selected: widget.selected,
      checked: widget.checked,
      inMutuallyExclusiveGroup: widget.inMutuallyExclusiveGroup,
      role: widget.role,
      label: widget.label,
      hint: widget.hint,
      child: FocusableActionDetector(
        enabled: onTap != null,
        mouseCursor: onTap == null ? SystemMouseCursors.basic : SystemMouseCursors.click,
        actions: {if (onTap != null) ActivateIntent: CallbackAction<ActivateIntent>(onInvoke: (_) => onTap())},
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: onTap,
          onTapDown: onTap == null ? null : (_) => _setPressed(true),
          onTapUp: onTap == null ? null : (_) => _setPressed(false),
          onTapCancel: onTap == null ? null : () => _setPressed(false),
          child: Opacity(opacity: _pressed && onTap != null ? 0.85 : 1, child: widget.child),
        ),
      ),
    );
  }
}

/// What [error] says, in [translations].
///
/// The limit of a `min`, `max`, `minLength` or `maxLength` error is written
/// with [translations]'s separators.
///
/// Internal to the package.
@internal
String openUIValidationMessage(OpenUITranslations translations, FormValidationError error) {
  final limit = error.limit ?? 0;
  return switch (error.code) {
    FormValidationErrorCode.required => translations.validationRequired,
    FormValidationErrorCode.requiredOption => translations.validationRequiredOption,
    FormValidationErrorCode.email => translations.validationEmail,
    FormValidationErrorCode.url => translations.validationUrl,
    FormValidationErrorCode.numeric => translations.validationNumeric,
    FormValidationErrorCode.min => translations.validationMin(limit),
    FormValidationErrorCode.max => translations.validationMax(limit),
    FormValidationErrorCode.minLength => translations.validationMinLength(limit.toInt()),
    FormValidationErrorCode.maxLength => translations.validationMaxLength(limit.toInt()),
    FormValidationErrorCode.pattern => translations.validationPattern,
  };
}
