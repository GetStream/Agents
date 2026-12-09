import 'package:flutter/scheduler.dart';
import 'package:flutter/widgets.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents_openui/src/core/openui_node.dart';
import 'package:stream_agents_openui/src/library/components/openui_fields.dart';
import 'package:stream_agents_openui/src/library/controls/controls.dart';
import 'package:stream_agents_openui/src/library/openui_component_scope.dart';
import 'package:stream_agents_openui/src/library/openui_translations.dart';
import 'package:stream_agents_openui/src/library/support/openui_actions.dart';
import 'package:stream_agents_openui/src/library/support/openui_form_fields.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';

/// Builds a `Form`: its `fields` and then its `buttons`, the fields' values
/// kept under its `name`.
///
/// A primary button in it checks the fields' `rules` before its action runs,
/// and shows the errors of those that fail.
///
/// Internal to the package.
@internal
Widget buildOpenUIForm(BuildContext context, OpenUIComponentScope scope) => _OpenUIForm(scope: scope);

class _OpenUIForm extends StatefulWidget {
  const _OpenUIForm({required this.scope});

  final OpenUIComponentScope scope;

  @override
  State<_OpenUIForm> createState() => _OpenUIFormState();
}

class _OpenUIFormState extends State<_OpenUIForm> {
  OpenUIFormValidation? _validation;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final runtime = OpenUIViewScope.of(context).runtime;
    (_validation ??= OpenUIFormValidation(runtime, widget.scope.text('name'))).runtime = runtime;
  }

  @override
  void didUpdateWidget(_OpenUIForm oldWidget) {
    super.didUpdateWidget(oldWidget);
    _validation!.formName = widget.scope.text('name');
  }

  @override
  void dispose() {
    _validation!.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final theme = OpenUIViewScope.of(context).theme;
    final scope = widget.scope;
    // The fields the form checks and keeps the defaults of, on screen or not:
    // a tab that isn't chosen, or an item that is closed, doesn't build its
    // fields. They are read again each time the reply changes, so what the
    // reply no longer holds is dropped, and none while it streams.
    final fields = scope.isStreaming ? const <OpenUIFormField>[] : collectOpenUIFormFields(scope.prop('fields'));
    _validation!.setFields(fields);
    return OpenUIFormScope(
      validation: _validation!,
      child: _FormFieldDefaults(
        scope: scope,
        fields: fields,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: theme.lSpacing,
          children: [scope.buildProp('fields'), scope.buildProp('buttons')],
        ),
      ),
    );
  }
}

// Keeps the defaults of the form's fields once the reply ends, after the
// frame, for the fields that are not on screen: those that are keep their own.
class _FormFieldDefaults extends StatefulWidget {
  const _FormFieldDefaults({required this.scope, required this.fields, required this.child});

  final OpenUIComponentScope scope;
  final List<OpenUIFormField> fields;
  final Widget child;

  @override
  State<_FormFieldDefaults> createState() => _FormFieldDefaultsState();
}

class _FormFieldDefaultsState extends State<_FormFieldDefaults> {
  bool _scheduled = false;

  @override
  void initState() {
    super.initState();
    _schedule();
  }

  @override
  void didUpdateWidget(_FormFieldDefaults oldWidget) {
    super.didUpdateWidget(oldWidget);
    _schedule();
  }

  void _schedule() {
    if (_scheduled || widget.fields.isEmpty) return;
    _scheduled = true;
    SchedulerBinding.instance.addPostFrameCallback((_) {
      _scheduled = false;
      if (!mounted || widget.scope.isStreaming) return;
      for (final field in widget.fields) {
        final scope = widget.scope.scopeOf(openUIChildrenOf([OpenUIElement(field.node)]).single);
        saveOpenUIFieldDefault(context, scope, field.node.typeName, openUIFieldDefault(scope));
      }
    });
  }

  @override
  Widget build(BuildContext context) => widget.child;
}

/// Builds a `FormControl`: its `label`, marked `*` when its `input` is
/// required, the `input`, and under it the input's error or, without one,
/// the control's `hint`.
///
/// Internal to the package.
@internal
Widget buildOpenUIFormControl(BuildContext context, OpenUIComponentScope scope) {
  final theme = OpenUIViewScope.of(context).theme;
  final colors = theme;
  final input = scope.child('input');
  final name = input == null ? null : scope.scopeOf(input).text('name');
  final error = name == null ? null : OpenUIFormScope.maybeOf(context)?.validation.errorOf(name);
  final hint = scope.text('hint') ?? '';
  final label = theme.bodySmall.copyWith(fontWeight: FontWeight.w500);
  final required = input != null && openUIIsRequired(scope.scopeOf(input).prop('rules'));
  // A field that is a single text box, or a picker, is named by the label.
  final named =
      input != null &&
      switch (input.type) {
        'Input' || 'TextArea' || 'Select' => true,
        'DatePicker' => scope.scopeOf(input).string('mode') != 'range',
        _ => false,
      };
  final labelAndInput = Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    spacing: theme.sSpacing,
    children: [
      Text.rich(
        TextSpan(
          children: [
            TextSpan(
              text: scope.text('label') ?? '',
              style: label.copyWith(color: colors.text),
            ),
            // The mark is drawn, but read as the field being required instead.
            if (required)
              TextSpan(
                text: ' *',
                semanticsLabel: '',
                style: label.copyWith(color: colors.error),
              ),
          ],
        ),
      ),
      if (required) Semantics(isRequired: true, child: scope.buildProp('input')) else scope.buildProp('input'),
    ],
  );
  return Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    spacing: theme.sSpacing,
    children: [
      if (named) MergeSemantics(child: labelAndInput) else labelAndInput,
      if (error != null)
        Semantics(
          liveRegion: true,
          child: OpenUIHelperText(
            openUIValidationMessage(OpenUITranslations.of(context), error),
            error: true,
          ),
        )
      else if (hint.isNotEmpty)
        Text(hint, style: theme.caption.copyWith(color: colors.secondaryText)),
    ],
  );
}

/// Whether [rules], a field's `rules` prop, make it required.
///
/// Internal to the package.
@internal
bool openUIIsRequired(OpenUIValue? rules) {
  return switch (rules) {
    OpenUIObject(:final fields) => fields['required'] == const OpenUIBool(true),
    OpenUIArray(:final items) => items.contains(const OpenUIString('required')),
    _ => false,
  };
}

/// [child], a form field named [name], checked with [rules] by the form it is
/// in while it shows and the reply isn't streaming.
///
/// Once the reply isn't streaming, [saveDefault] runs after the frame, to
/// keep the value the field shows by default.
///
/// Internal to the package.
@internal
class OpenUIFieldHost extends StatefulWidget {
  /// Creates the host of the field [name].
  const OpenUIFieldHost({
    super.key,
    required this.name,
    required this.rules,
    required this.binding,
    required this.isStreaming,
    required this.child,
    this.saveDefault,
  });

  /// The field's name.
  final String name;

  /// The field's `rules` prop.
  final OpenUIValue? rules;

  /// The field's `value` prop, which may bind it to a `$variable`.
  final OpenUIValue? binding;

  /// Whether the reply is still streaming.
  final bool isStreaming;

  /// Keeps the value the field shows by default, or `null` when it has none.
  final VoidCallback? saveDefault;

  /// The field.
  final Widget child;

  @override
  State<OpenUIFieldHost> createState() => _OpenUIFieldHostState();
}

class _OpenUIFieldHostState extends State<OpenUIFieldHost> {
  OpenUIFormValidation? _validation;
  String? _registered;

  @override
  void initState() {
    super.initState();
    if (!widget.isStreaming) _scheduleDefault();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _register();
  }

  @override
  void didUpdateWidget(OpenUIFieldHost oldWidget) {
    super.didUpdateWidget(oldWidget);
    _register();
    if (oldWidget.isStreaming && !widget.isStreaming) _scheduleDefault();
  }

  @override
  void dispose() {
    if (_registered case final name?) _validation?.unregister(name, this);
    super.dispose();
  }

  void _register() {
    final validation = context.getInheritedWidgetOfExactType<OpenUIFormScope>()?.validation;
    if (_registered case final name?) _validation?.unregister(name, this);
    _registered = null;
    _validation = validation;
    final rules = widget.rules;
    if (validation == null || widget.isStreaming || rules == null || rules is OpenUINull) return;
    validation.register(widget.name, rules, widget.binding, this);
    _registered = widget.name;
  }

  void _scheduleDefault() {
    if (widget.saveDefault == null) return;
    SchedulerBinding.instance.addPostFrameCallback((_) {
      if (mounted && !widget.isStreaming) widget.saveDefault?.call();
    });
  }

  @override
  Widget build(BuildContext context) => widget.child;
}
