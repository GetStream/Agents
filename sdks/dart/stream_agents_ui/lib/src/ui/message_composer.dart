import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';

import 'ai_theme.dart';

/// Callback invoked when the user taps the attachment button in [MessageComposer].
///
/// Return the attachments selected by your picker (e.g. `image_picker` or `file_picker`), or an
/// empty list / `null` if cancelled.
typedef AIAttachmentPicker = Future<List<ComposerAttachment>?> Function(BuildContext context);

/// Callback invoked when the user submits a message from a standalone [MessageComposer].
typedef AIComposerSendCallback =
    void Function(String text, List<ComposerAttachment> attachments, ChatOption? option);

/// Self-contained Material 3 chat composer bound directly to an [AgentSessionController] (or a
/// standalone [MessageComposerController]).
///
/// Supports multiline pill input, Send/Stop morphing, queued [ComposerAttachment] previews with
/// removal chips, selectable [ChatOption] chips (such as `"Think harder"`), pluggable
/// [onPickAttachments] and [onDictate] speech hooks (forcing zero native plugins), and optional
/// [leading], [trailing], [onVoicePressed], and [inputWrapper] slots.
class MessageComposer extends StatefulWidget {
  /// Creates a [MessageComposer] bound directly to an [AgentSessionController].
  const MessageComposer({
    super.key,
    required AgentSessionController this.session,
    this.onVoicePressed,
    this.onPickAttachments,
    this.onDictate,
    this.isDictating = false,
    this.leading,
    this.trailing,
    this.inputWrapper,
    this.hintText,
    this.focusNode,
    this.minLines = 1,
    this.maxLines = 8,
    this.textInputAction = TextInputAction.newline,
    this.allowSendWhileGenerating = false,
    this.enabled,
    this.safeArea = true,
    this.padding = const EdgeInsets.fromLTRB(12, 8, 12, 12),
    this.fillColor,
    this.borderColor,
  }) : controller = null,
       onSend = null,
       onStop = null;

  /// Creates a standalone [MessageComposer] driven by a [MessageComposerController] and callbacks.
  const MessageComposer.standalone({
    super.key,
    required MessageComposerController this.controller,
    this.onSend,
    this.onStop,
    this.onVoicePressed,
    this.onPickAttachments,
    this.onDictate,
    this.isDictating = false,
    this.leading,
    this.trailing,
    this.inputWrapper,
    this.hintText,
    this.focusNode,
    this.minLines = 1,
    this.maxLines = 8,
    this.textInputAction = TextInputAction.newline,
    this.allowSendWhileGenerating = false,
    this.enabled = true,
    this.safeArea = true,
    this.padding = const EdgeInsets.fromLTRB(12, 8, 12, 12),
    this.fillColor,
    this.borderColor,
  }) : session = null;

  /// Session controller whose [AgentSessionController.composer], [AgentSessionController.send], and
  /// [AgentSessionController.stop] power this composer.
  final AgentSessionController? session;

  /// Standalone composer controller when constructed via [MessageComposer.standalone].
  final MessageComposerController? controller;

  /// Send callback when constructed via [MessageComposer.standalone].
  final AIComposerSendCallback? onSend;

  /// Stop callback when constructed via [MessageComposer.standalone].
  final VoidCallback? onStop;

  /// Optional voice handoff callback. Renders a circular waveform button when non-null.
  final VoidCallback? onVoicePressed;

  /// Optional pluggable attachment picker callback. Renders an add-attachment `+` button when
  /// non-null (or when [MessageComposerController.chatOptions] is non-empty).
  final AIAttachmentPicker? onPickAttachments;

  /// Optional pluggable speech-to-text dictation callback. Renders a microphone button when
  /// non-null.
  final VoidCallback? onDictate;

  /// Whether [onDictate] is actively recording dictation (highlights the mic button).
  final bool isDictating;

  /// Optional custom widget placed before the input pill.
  final Widget? leading;

  /// Optional custom widget placed after the input pill and before the optional voice button.
  final Widget? trailing;

  /// Optional wrapper around the input pill (for example a frosted glass `BackdropFilter`).
  final Widget Function(BuildContext context, Widget child)? inputWrapper;

  /// Placeholder text shown when the field is empty. Defaults to `'Ask anything…'`.
  final String? hintText;

  /// Optional focus node for the text field.
  final FocusNode? focusNode;

  /// Minimum visible lines. Defaults to `1`.
  final int minLines;

  /// Maximum visible lines. Defaults to `8`.
  final int maxLines;

  /// Keyboard action type. Defaults to [TextInputAction.newline].
  final TextInputAction textInputAction;

  /// Whether sending is permitted while the agent is generating a reply.
  final bool allowSendWhileGenerating;

  /// Optional explicit enabled override. Defaults to `session.canSend` or `true`.
  final bool? enabled;

  /// Whether to wrap the composer in a bottom [SafeArea]. Defaults to `true`.
  final bool safeArea;

  /// Outer padding around the composer bar.
  final EdgeInsetsGeometry padding;

  /// Optional fill color override for the input pill.
  final Color? fillColor;

  /// Optional border color override for the input pill.
  final Color? borderColor;

  @override
  State<MessageComposer> createState() => _MessageComposerState();
}

class _MessageComposerState extends State<MessageComposer> {
  MessageComposerController get _composer => widget.session?.composer ?? widget.controller!;

  bool get _isEnabled => widget.enabled ?? widget.session?.canSend ?? true;

  late final ValueNotifier<bool> _enabledNotifier;
  late final ValueNotifier<bool> _hasContentNotifier;
  late final ValueNotifier<bool> _isGeneratingNotifier;
  late final ValueNotifier<List<ComposerAttachment>> _attachmentsNotifier;
  late final ValueNotifier<ChatOption?> _selectedOptionNotifier;
  late final Listenable _actionListenable;
  late final Listenable _controlsEnabledListenable;

  @override
  void initState() {
    super.initState();
    final composer = _composer;
    _enabledNotifier = ValueNotifier<bool>(_isEnabled);
    _hasContentNotifier = ValueNotifier<bool>(composer.hasContent);
    _isGeneratingNotifier = ValueNotifier<bool>(composer.isGenerating);
    _attachmentsNotifier = ValueNotifier<List<ComposerAttachment>>(composer.attachments);
    _selectedOptionNotifier = ValueNotifier<ChatOption?>(composer.selectedChatOption);
    _actionListenable = Listenable.merge([
      _hasContentNotifier,
      _isGeneratingNotifier,
      _enabledNotifier,
    ]);
    _controlsEnabledListenable = Listenable.merge([_isGeneratingNotifier, _enabledNotifier]);
    composer.addListener(_syncComposerState);
    widget.session?.addListener(_syncSessionState);
  }

  @override
  void didUpdateWidget(MessageComposer oldWidget) {
    super.didUpdateWidget(oldWidget);
    final oldComposer = oldWidget.session?.composer ?? oldWidget.controller!;
    final newComposer = _composer;
    if (!identical(oldComposer, newComposer)) {
      oldComposer.removeListener(_syncComposerState);
      newComposer.addListener(_syncComposerState);
    }
    if (!identical(oldWidget.session, widget.session)) {
      oldWidget.session?.removeListener(_syncSessionState);
      widget.session?.addListener(_syncSessionState);
    }
    _syncComposerState();
    _syncSessionState();
  }

  @override
  void dispose() {
    _composer.removeListener(_syncComposerState);
    widget.session?.removeListener(_syncSessionState);
    _enabledNotifier.dispose();
    _hasContentNotifier.dispose();
    _isGeneratingNotifier.dispose();
    _attachmentsNotifier.dispose();
    _selectedOptionNotifier.dispose();
    super.dispose();
  }

  void _syncComposerState() {
    final composer = _composer;
    _hasContentNotifier.value = composer.hasContent;
    _isGeneratingNotifier.value = composer.isGenerating;
    _attachmentsNotifier.value = composer.attachments;
    _selectedOptionNotifier.value = composer.selectedChatOption;
  }

  void _syncSessionState() {
    _enabledNotifier.value = _isEnabled;
  }

  void _handleSend() {
    final composer = _composer;
    if (!composer.hasContent) return;
    final text = composer.text;
    final attachments = composer.attachments;
    final option = composer.selectedChatOption;
    composer.clear();

    if (widget.session case final session?) {
      unawaited(session.send(text, attachments: attachments, chatOption: option));
    } else {
      widget.onSend?.call(text, attachments, option);
    }
  }

  void _handleStop() {
    if (widget.session case final session?) {
      unawaited(session.stop());
    } else {
      widget.onStop?.call();
    }
  }

  Future<void> _handlePickAttachments() async {
    final picker = widget.onPickAttachments;
    if (picker == null) return;
    final picked = await picker(context);
    if (!mounted || picked == null || picked.isEmpty) return;
    _composer.addAttachments(picked);
  }

  void _showOptionsMenu() {
    final composer = _composer;
    final options = composer.chatOptions;
    if (options.isEmpty && widget.onPickAttachments != null) {
      unawaited(_handlePickAttachments());
      return;
    }

    unawaited(
      showModalBottomSheet<void>(
        context: context,
        showDragHandle: true,
        builder: (sheetContext) {
          final aiTheme = AITheme.of(sheetContext);
          return SafeArea(
            top: false,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (widget.onPickAttachments != null && composer.canAddMoreAttachments)
                    ListTile(
                      leading: Icon(
                        Icons.add_photo_alternate_outlined,
                        color: aiTheme.primaryColor,
                      ),
                      title: const Text('Add photos'),
                      onTap: () {
                        Navigator.of(sheetContext).pop();
                        unawaited(_handlePickAttachments());
                      },
                    ),
                  for (final option in options)
                    ListTile(
                      leading: Icon(
                        option.icon ?? Icons.auto_awesome_outlined,
                        color: composer.selectedChatOption == option
                            ? aiTheme.primaryColor
                            : aiTheme.textSecondaryColor,
                      ),
                      title: Text(option.text),
                      subtitle: option.description != null ? Text(option.description!) : null,
                      trailing: composer.selectedChatOption == option
                          ? Icon(Icons.check_rounded, color: aiTheme.primaryColor)
                          : null,
                      onTap: () {
                        composer.toggleChatOption(option);
                        Navigator.of(sheetContext).pop();
                      },
                    ),
                ],
              ),
            ),
          );
        },
      ),
    );
  }

  KeyEventResult _handleKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    if (event.logicalKey != LogicalKeyboardKey.enter &&
        event.logicalKey != LogicalKeyboardKey.numpadEnter) {
      return KeyEventResult.ignored;
    }
    final hardware = HardwareKeyboard.instance;
    if (hardware.isMetaPressed || hardware.isControlPressed) {
      if (_isEnabled && (!_composer.isGenerating || widget.allowSendWhileGenerating)) {
        _handleSend();
        return KeyEventResult.handled;
      }
    }
    return KeyEventResult.ignored;
  }

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final isDark = Theme.of(context).brightness == Brightness.dark;
    final composer = _composer;
    final showAddButton =
        widget.leading == null &&
        (widget.onPickAttachments != null || composer.chatOptions.isNotEmpty);

    final effectiveFill =
        widget.fillColor ??
        aiTheme.composerFillColor ??
        (isDark ? const Color(0xFF1C1C1C) : const Color(0xFFFFFFFF));
    final effectiveBorder =
        widget.borderColor ??
        aiTheme.composerBorderColor ??
        (isDark ? const Color(0xFF323232) : const Color(0xFFD5DBE1));
    final iconColor = aiTheme.composerIconColor ?? aiTheme.textPrimaryColor ?? Colors.black87;
    final sendColor =
        aiTheme.composerSendColor ?? aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary;
    final stopColor =
        aiTheme.composerStopColor ?? aiTheme.errorColor ?? Theme.of(context).colorScheme.error;
    final actionFg = aiTheme.composerActionForegroundColor ?? Colors.white;

    Widget inputPill = DecoratedBox(
      decoration: BoxDecoration(
        color: effectiveFill,
        borderRadius: BorderRadius.circular(26),
        border: Border.all(color: effectiveBorder),
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          ValueListenableBuilder<List<ComposerAttachment>>(
            valueListenable: _attachmentsNotifier,
            builder: (context, attachments, _) => attachments.isEmpty
                ? const SizedBox.shrink()
                : _AttachmentStrip(composer: composer, attachments: attachments),
          ),
          ValueListenableBuilder<ChatOption?>(
            valueListenable: _selectedOptionNotifier,
            builder: (context, option, _) => option == null
                ? const SizedBox.shrink()
                : Padding(
                    padding: const EdgeInsets.fromLTRB(12, 8, 12, 0),
                    child: Align(
                      alignment: AlignmentDirectional.centerStart,
                      child: _SelectedOptionChip(
                        option: option,
                        onClear: () => composer.selectChatOption(null),
                      ),
                    ),
                  ),
          ),
          Row(
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              Expanded(
                child: ValueListenableBuilder<bool>(
                  valueListenable: _enabledNotifier,
                  builder: (context, isEnabled, _) => Focus(
                    onKeyEvent: _handleKeyEvent,
                    child: TextField(
                      controller: composer.textEditingController,
                      focusNode: widget.focusNode,
                      enabled: isEnabled,
                      minLines: widget.minLines,
                      maxLines: widget.maxLines,
                      textInputAction: widget.textInputAction,
                      textCapitalization: TextCapitalization.sentences,
                      style: TextStyle(color: aiTheme.textPrimaryColor, fontSize: 15, height: 1.4),
                      decoration: InputDecoration(
                        hintText: widget.hintText ?? 'Ask anything…',
                        hintStyle: TextStyle(color: aiTheme.textTertiaryColor),
                        border: InputBorder.none,
                        isDense: true,
                        contentPadding: const EdgeInsets.fromLTRB(16, 12, 8, 12),
                      ),
                      onSubmitted: widget.textInputAction == TextInputAction.send
                          ? (_) {
                              final canSendNow =
                                  composer.hasContent &&
                                  (!composer.isGenerating || widget.allowSendWhileGenerating);
                              if (canSendNow) _handleSend();
                            }
                          : null,
                    ),
                  ),
                ),
              ),
              if (widget.onDictate case final dictate?)
                ListenableBuilder(
                  listenable: _controlsEnabledListenable,
                  builder: (context, _) => Padding(
                    padding: const EdgeInsets.only(bottom: 4),
                    child: IconButton(
                      tooltip: widget.isDictating ? 'Stop dictation' : 'Dictate',
                      onPressed: _enabledNotifier.value && !_isGeneratingNotifier.value
                          ? dictate
                          : null,
                      icon: Icon(
                        widget.isDictating ? Icons.mic_rounded : Icons.mic_none_rounded,
                        color: widget.isDictating ? stopColor : iconColor,
                        size: 20,
                      ),
                    ),
                  ),
                ),
              Padding(
                padding: const EdgeInsets.fromLTRB(0, 4, 5, 5),
                child: ListenableBuilder(
                  listenable: _actionListenable,
                  builder: (context, _) {
                    final isGenerating = _isGeneratingNotifier.value;
                    final canSendNow =
                        _hasContentNotifier.value &&
                        (!isGenerating || widget.allowSendWhileGenerating);
                    return _ComposerActionButton(
                      isGenerating: isGenerating && !widget.allowSendWhileGenerating,
                      canSend: canSendNow && _enabledNotifier.value,
                      sendColor: sendColor,
                      stopColor: stopColor,
                      foregroundColor: actionFg,
                      onSend: _handleSend,
                      onStop: _handleStop,
                    );
                  },
                ),
              ),
            ],
          ),
        ],
      ),
    );

    if (widget.inputWrapper case final wrap?) {
      inputPill = wrap(context, inputPill);
    }

    final row = Row(
      crossAxisAlignment: CrossAxisAlignment.end,
      spacing: 8,
      children: [
        if (widget.leading case final customLeading?)
          customLeading
        else if (showAddButton)
          ListenableBuilder(
            listenable: _controlsEnabledListenable,
            builder: (context, _) => Padding(
              padding: const EdgeInsets.only(bottom: 3),
              child: Material(
                color: aiTheme.surfaceSubtleColor,
                shape: CircleBorder(side: BorderSide(color: effectiveBorder)),
                clipBehavior: Clip.antiAlias,
                child: IconButton(
                  tooltip: composer.chatOptions.isNotEmpty ? 'Options' : 'Add attachment',
                  onPressed: _enabledNotifier.value && !_isGeneratingNotifier.value
                      ? _showOptionsMenu
                      : null,
                  icon: Icon(Icons.add_rounded, color: iconColor, size: 22),
                ),
              ),
            ),
          ),
        Expanded(child: inputPill),
        ?widget.trailing,
        if (widget.onVoicePressed case final voiceCallback?)
          Padding(
            padding: const EdgeInsets.only(bottom: 3),
            child: Material(
              color: isDark ? const Color(0xFFFFFFFF) : const Color(0xFF1A1B25),
              shape: const CircleBorder(),
              clipBehavior: Clip.antiAlias,
              child: IconButton(
                tooltip: 'Start voice',
                icon: Icon(
                  Icons.graphic_eq_rounded,
                  color: isDark ? const Color(0xFF000000) : const Color(0xFFFFFFFF),
                ),
                onPressed: voiceCallback,
              ),
            ),
          ),
      ],
    );

    Widget content = Padding(
      padding: widget.padding,
      child: ValueListenableBuilder<bool>(
        valueListenable: _enabledNotifier,
        child: row,
        builder: (context, isEnabled, child) => IgnorePointer(
          ignoring: !isEnabled,
          child: Opacity(opacity: isEnabled ? 1 : 0.5, child: child),
        ),
      ),
    );
    if (widget.safeArea) {
      content = SafeArea(top: false, child: content);
    }
    return content;
  }
}

class _ComposerActionButton extends StatelessWidget {
  const _ComposerActionButton({
    required this.isGenerating,
    required this.canSend,
    required this.sendColor,
    required this.stopColor,
    required this.foregroundColor,
    required this.onSend,
    required this.onStop,
  });

  final bool isGenerating;
  final bool canSend;
  final Color sendColor;
  final Color stopColor;
  final Color foregroundColor;
  final VoidCallback onSend;
  final VoidCallback onStop;

  @override
  Widget build(BuildContext context) {
    final bg = isGenerating
        ? stopColor
        : canSend
        ? sendColor
        : sendColor.withValues(alpha: 0.28);
    final fg = isGenerating || canSend ? foregroundColor : foregroundColor.withValues(alpha: 0.65);

    return Semantics(
      button: true,
      label: isGenerating ? 'Stop generating' : 'Send message',
      child: Material(
        color: bg,
        shape: const CircleBorder(),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: isGenerating
              ? onStop
              : canSend
              ? onSend
              : null,
          child: SizedBox.square(
            dimension: 36,
            child: Center(
              child: Icon(
                isGenerating ? Icons.stop_rounded : Icons.arrow_upward_rounded,
                size: 20,
                color: fg,
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _SelectedOptionChip extends StatelessWidget {
  const _SelectedOptionChip({required this.option, required this.onClear});

  final ChatOption option;
  final VoidCallback onClear;

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final primary = aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: primary.withValues(alpha: 0.12),
        borderRadius: BorderRadius.circular(16),
      ),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(10, 4, 4, 4),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          spacing: 6,
          children: [
            if (option.icon case final icon?) Icon(icon, size: 14, color: primary),
            Text(
              option.text,
              style: TextStyle(color: primary, fontSize: 12, fontWeight: FontWeight.w500),
            ),
            GestureDetector(
              onTap: onClear,
              child: Padding(
                padding: const EdgeInsets.all(2),
                child: Icon(Icons.close_rounded, size: 14, color: primary),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _AttachmentStrip extends StatelessWidget {
  const _AttachmentStrip({required this.composer, required this.attachments});

  final MessageComposerController composer;
  final List<ComposerAttachment> attachments;

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    return SizedBox(
      height: 72,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.fromLTRB(12, 10, 12, 2),
        itemCount: attachments.length,
        separatorBuilder: (_, _) => const SizedBox(width: 8),
        itemBuilder: (context, index) {
          final item = attachments[index];
          return Stack(
            clipBehavior: Clip.none,
            children: [
              ClipRRect(
                borderRadius: BorderRadius.circular(10),
                child: item.bytes != null
                    ? Image.memory(item.bytes!, width: 58, height: 58, fit: BoxFit.cover)
                    : Container(
                        width: 58,
                        height: 58,
                        color: aiTheme.surfaceSubtleColor,
                        alignment: Alignment.center,
                        child: Icon(Icons.image_outlined, color: aiTheme.textSecondaryColor),
                      ),
              ),
              Positioned(
                top: -4,
                right: -4,
                child: GestureDetector(
                  onTap: () => composer.removeAttachmentAt(index),
                  child: Container(
                    width: 20,
                    height: 20,
                    decoration: BoxDecoration(
                      color: Colors.black.withValues(alpha: 0.72),
                      shape: BoxShape.circle,
                    ),
                    alignment: Alignment.center,
                    child: const Icon(Icons.close_rounded, size: 13, color: Colors.white),
                  ),
                ),
              ),
            ],
          );
        },
      ),
    );
  }
}
