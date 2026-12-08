import 'package:flutter/widgets.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';

/// State controller for `MessageComposer`, managing the draft text, queued [ComposerAttachment]s,
/// selectable [ChatOption]s (e.g. `"Think harder"`), and live generation status.
class MessageComposerController extends ChangeNotifier {
  /// Creates a [MessageComposerController].
  MessageComposerController({
    TextEditingController? textEditingController,
    List<ChatOption> chatOptions = const [],
    ChatOption? initialChatOption,
    this.maxAttachments = 10,
  }) : _ownsTextController = textEditingController == null,
       textEditingController = textEditingController ?? TextEditingController(),
       chatOptions = List<ChatOption>.unmodifiable(chatOptions),
       _selectedChatOption = initialChatOption {
    _lastText = this.textEditingController.text;
    this.textEditingController.addListener(_onTextChanged);
  }

  final bool _ownsTextController;

  /// Underlying [TextEditingController] driving the composer input field.
  final TextEditingController textEditingController;

  /// Available selectable options offered in the composer (e.g. `"Think harder"`).
  final List<ChatOption> chatOptions;

  /// Maximum number of attachments allowed in a single message. Defaults to `10`.
  final int maxAttachments;

  final List<ComposerAttachment> _attachments = [];
  List<ComposerAttachment> _unmodifiableAttachments = const [];
  ChatOption? _selectedChatOption;
  late String _lastText;
  bool _isGenerating = false;
  bool _disposed = false;

  /// Current raw text in the composer field.
  String get text => textEditingController.text;

  /// Sets the text in the composer field.
  set text(String value) => textEditingController.text = value;

  /// Queued attachments ready to send with the next message.
  List<ComposerAttachment> get attachments => _unmodifiableAttachments;

  /// Currently selected [ChatOption], or `null` if none is selected.
  ChatOption? get selectedChatOption => _selectedChatOption;

  /// Whether the agent is currently generating a reply (used to morph Send into Stop).
  bool get isGenerating => _isGenerating;

  /// Whether the composer has non-blank text or at least one queued attachment.
  bool get hasContent => textEditingController.text.trim().isNotEmpty || _attachments.isNotEmpty;

  /// Whether more attachments can still be added under [maxAttachments].
  bool get canAddMoreAttachments => _attachments.length < maxAttachments;

  void _syncAttachmentsView() {
    _unmodifiableAttachments = _attachments.isEmpty
        ? const []
        : List<ComposerAttachment>.unmodifiable(_attachments);
  }

  /// Updates [isGenerating] and notifies listeners when it changes.
  void setGenerating(bool generating) {
    if (_disposed || _isGenerating == generating) return;
    _isGenerating = generating;
    notifyListeners();
  }

  /// Appends [items] up to [maxAttachments] and notifies listeners.
  void addAttachments(Iterable<ComposerAttachment> items) {
    if (_disposed) return;
    var changed = false;
    for (final item in items) {
      if (_attachments.length >= maxAttachments) break;
      _attachments.add(item);
      changed = true;
    }
    if (changed) {
      _syncAttachmentsView();
      notifyListeners();
    }
  }

  /// Removes a single [attachment] from the queued list.
  void removeAttachment(ComposerAttachment attachment) {
    if (_disposed) return;
    if (_attachments.remove(attachment)) {
      _syncAttachmentsView();
      notifyListeners();
    }
  }

  /// Removes the attachment at [index].
  void removeAttachmentAt(int index) {
    if (_disposed || index < 0 || index >= _attachments.length) return;
    _attachments.removeAt(index);
    _syncAttachmentsView();
    notifyListeners();
  }

  /// Clears all queued attachments.
  void clearAttachments() {
    if (_disposed || _attachments.isEmpty) return;
    _attachments.clear();
    _syncAttachmentsView();
    notifyListeners();
  }

  /// Selects [option], or clears the active selection when `null`.
  void selectChatOption(ChatOption? option) {
    if (_disposed || _selectedChatOption == option) return;
    _selectedChatOption = option;
    notifyListeners();
  }

  /// Toggles [option]: selects it if unselected, or clears it if already selected.
  void toggleChatOption(ChatOption option) =>
      selectChatOption(_selectedChatOption == option ? null : option);

  /// Clears the draft text and queued attachments while keeping [selectedChatOption] unless
  /// [clearChatOption] is `true`.
  void clear({bool clearChatOption = false}) {
    if (_disposed) return;
    final hadAttachments = _attachments.isNotEmpty;
    final hadOption = clearChatOption && _selectedChatOption != null;
    if (hadAttachments) {
      _attachments.clear();
      _syncAttachmentsView();
    }
    if (clearChatOption) _selectedChatOption = null;
    if (textEditingController.text.isNotEmpty) {
      textEditingController.clear();
    } else if (hadAttachments || hadOption) {
      notifyListeners();
    }
  }

  void _onTextChanged() {
    if (_disposed) return;
    final nextText = textEditingController.text;
    if (nextText == _lastText) return;
    _lastText = nextText;
    notifyListeners();
  }

  @override
  void dispose() {
    if (_disposed) return;
    _disposed = true;
    textEditingController.removeListener(_onTextChanged);
    if (_ownsTextController) {
      textEditingController.dispose();
    }
    super.dispose();
  }
}
