import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_core_flutter/core.dart';

/// Day-sectioning helpers for grouping conversations returned by [AIConversationListController].
abstract final class Conversations {
  /// The conversations under Today, Yesterday, This week and then their month, in the
  /// router's order.
  ///
  /// A day can appear twice: the list is in order of activity, and the days are when each
  /// conversation started, which is all a [Session] here says.
  static List<({String title, List<Session> items})> sections(
    List<Session> sessions, {
    required DateTime now,
  }) {
    final days = <({String title, List<Session> items})>[];
    for (final session in sessions) {
      final title = dayTitle(session.createdAt, now: now);
      if (days.lastOrNull?.title == title) {
        days.last.items.add(session);
      } else {
        days.add((title: title, items: [session]));
      }
    }
    return days;
  }

  /// What a conversation started at [date] is listed under, seen at [now].
  ///
  /// Counted in the phone's calendar days, so a conversation is under This week for the five
  /// days before yesterday, whatever the time it started.
  static String dayTitle(DateTime date, {required DateTime now}) {
    final local = date.toLocal();
    // The days as UTC dates, so a night when the clocks change is a day like any other.
    final today = DateTime.utc(now.year, now.month, now.day);
    final day = DateTime.utc(local.year, local.month, local.day);
    final daysAgo = today.difference(day).inDays;
    if (daysAgo <= 0) return 'Today';
    if (daysAgo == 1) return 'Yesterday';
    if (daysAgo < 7) return 'This week';
    return DateFormat('MMMM y').format(local);
  }
}

extension SessionTitle on Session {
  /// What a conversation is called in the list: the router's title once it has given it one.
  String get displayTitle => title.isEmpty ? 'New conversation' : title;
}

/// The sidebar: a new conversation, a search, and the conversations there were, by day.
class ConversationList extends StatefulWidget {
  const ConversationList({
    super.key,
    required this.conversations,
    required this.selected,
    required this.onNew,
    required this.onSettings,
    required this.onOpen,
    required this.onDelete,
  });

  final AIConversationListController conversations;

  /// The conversation open beside this, or null for a new one.
  final String? selected;
  final VoidCallback onNew;
  final VoidCallback onSettings;
  final ValueChanged<Session> onOpen;
  final ValueChanged<Session> onDelete;

  @override
  State<ConversationList> createState() => _ConversationListState();
}

class _ConversationListState extends State<ConversationList> {
  late final _search = TextEditingController(text: widget.conversations.query);

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  Future<void> _showActions(Session session) async {
    final conversations = widget.conversations;
    final pinned = session.pinnedAt != null;
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      builder: (sheetContext) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            StreamListTile(
              leading: Icon(pinned ? Icons.push_pin_outlined : Icons.push_pin),
              title: Text(pinned ? 'Unpin' : 'Pin'),
              onTap: () {
                Navigator.of(sheetContext).pop();
                unawaited(
                  (pinned ? conversations.unpin(session) : conversations.pin(session)).then<void>(
                    (_) {},
                    onError: (Object _) {},
                  ),
                );
              },
            ),
            StreamListTile(
              leading: Icon(context.streamIcons.edit),
              title: const Text('Rename'),
              onTap: () {
                Navigator.of(sheetContext).pop();
                unawaited(_rename(session));
              },
            ),
            StreamListTile(
              leading: Icon(Icons.delete_outline, color: context.streamColorScheme.accentError),
              title: Text(
                'Delete',
                style: context.streamTextTheme.bodyDefault.copyWith(
                  color: context.streamColorScheme.accentError,
                ),
              ),
              onTap: () {
                Navigator.of(sheetContext).pop();
                widget.onDelete(session);
              },
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _rename(Session session) async {
    final input = TextEditingController(text: session.title);
    try {
      final renamed = await showDialog<String>(
        context: context,
        builder: (dialogContext) => AlertDialog(
          title: const Text('Rename conversation'),
          content: TextField(
            controller: input,
            autofocus: true,
            textInputAction: TextInputAction.done,
            decoration: const InputDecoration(hintText: 'Conversation title'),
            onSubmitted: (value) => Navigator.of(dialogContext).pop(value),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: const Text('Cancel'),
            ),
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(input.text),
              child: const Text('Save'),
            ),
          ],
        ),
      );
      final title = renamed?.trim();
      if (title == null || title.isEmpty || title == session.title) return;
      unawaited(
        widget.conversations.rename(session, title).then<void>((_) {}, onError: (Object _) {}),
      );
    } finally {
      input.dispose();
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    final text = context.streamTextTheme;
    final spacing = context.streamSpacing;
    final conversations = widget.conversations;
    return SafeArea(
      child: ListenableBuilder(
        listenable: conversations,
        builder: (context, _) {
          final sections = Conversations.sections(conversations.items, now: DateTime.now());
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  Expanded(
                    child: StreamListTile(
                      leading: Icon(context.streamIcons.edit),
                      title: const Text('New chat'),
                      titleTextStyle: text.bodyEmphasis.copyWith(color: colors.textPrimary),
                      onTap: widget.onNew,
                    ),
                  ),
                  Padding(
                    padding: EdgeInsets.only(right: spacing.xs),
                    child: StreamButton.icon(
                      style: .secondary,
                      type: .ghost,
                      tooltip: 'Settings',
                      onPressed: widget.onSettings,
                      icon: const Icon(Icons.settings_outlined),
                    ),
                  ),
                ],
              ),
              Padding(
                padding: EdgeInsets.symmetric(horizontal: spacing.md),
                child: StreamTextInput(
                  controller: _search,
                  onChanged: conversations.setQuery,
                  textInputAction: TextInputAction.search,
                  leading: Icon(context.streamIcons.search),
                  hintText: 'Search conversations',
                ),
              ),
              Expanded(
                child: RefreshIndicator(
                  onRefresh: conversations.reload,
                  child: NotificationListener<ScrollNotification>(
                    onNotification: (notification) {
                      if (conversations.hasMore &&
                          !conversations.isLoadingMore &&
                          notification.metrics.extentAfter < 200) {
                        unawaited(conversations.loadMore());
                      }
                      return false;
                    },
                    child: ListView(
                      children: [
                        if (conversations.isLoading && conversations.items.isEmpty)
                          const Padding(
                            padding: EdgeInsets.all(24),
                            child: Center(child: CircularProgressIndicator.adaptive()),
                          ),
                        for (final section in sections) ...[
                          Padding(
                            padding: EdgeInsets.fromLTRB(
                              spacing.md,
                              spacing.md,
                              spacing.md,
                              spacing.xxs,
                            ),
                            child: Text(
                              section.title,
                              style: text.captionEmphasis.copyWith(color: colors.textSecondary),
                            ),
                          ),
                          for (final session in section.items)
                            _ConversationRow(
                              session: session,
                              isSelected: session.id == widget.selected,
                              onOpen: () => widget.onOpen(session),
                              onDelete: () => widget.onDelete(session),
                              onLongPress: () => unawaited(_showActions(session)),
                            ),
                        ],
                        if (conversations.isLoadingMore)
                          const Padding(
                            padding: EdgeInsets.all(16),
                            child: Center(child: CircularProgressIndicator.adaptive()),
                          ),
                        if (conversations.error case final error?)
                          Padding(
                            padding: EdgeInsets.all(spacing.md),
                            child: Text(
                              error.message,
                              style: text.captionDefault.copyWith(color: colors.accentError),
                            ),
                          ),
                      ],
                    ),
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

/// A conversation in the list, which a swipe deletes and a long press pins or renames.
class _ConversationRow extends StatelessWidget {
  const _ConversationRow({
    required this.session,
    required this.isSelected,
    required this.onOpen,
    required this.onDelete,
    required this.onLongPress,
  });

  final Session session;
  final bool isSelected;
  final VoidCallback onOpen;
  final VoidCallback onDelete;
  final VoidCallback onLongPress;

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    final text = context.streamTextTheme;
    return Dismissible(
      key: ValueKey(session.id),
      direction: DismissDirection.endToStart,
      onDismissed: (_) => onDelete(),
      background: Container(
        color: colors.accentError,
        alignment: Alignment.centerRight,
        padding: EdgeInsets.symmetric(horizontal: context.streamSpacing.md),
        child: Text('Delete', style: text.bodyEmphasis.copyWith(color: colors.textOnAccent)),
      ),
      child: StreamListTile(
        title: Text(session.displayTitle, maxLines: 1, overflow: TextOverflow.ellipsis),
        titleTextStyle: (isSelected ? text.bodyEmphasis : text.bodyDefault).copyWith(
          color: colors.textPrimary,
        ),
        trailing: session.pinnedAt != null
            ? Icon(Icons.push_pin, size: 16, color: colors.textSecondary)
            : null,
        selected: isSelected,
        onTap: onOpen,
        onLongPress: onLongPress,
      ),
    );
  }
}
