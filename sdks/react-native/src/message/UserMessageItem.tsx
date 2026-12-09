import { useContext } from "react";
import { I18nManager, Pressable, StyleSheet, Text, View } from "react-native";

import { useAIIcons } from "../icons";
import { primitives } from "../internal/tokens";
import { type UserMessageParams, useComponentFactory } from "../session/AgentSessionComponentFactory";
import { EditingComposerContext } from "../session/editing";
import { useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";
import { AIBranchSwitcher } from "./AIBranchSwitcher";

export type UserMessageItemProps = UserMessageParams;

/**
 * A message the person sent: its attachments, then its text in a bubble on the trailing side, and
 * a ‹ i/n › switcher under it when it has several versions. With `onEdit`, its edit button puts
 * the text in the composer of the `MessageList` around it, and sending from there saves the edit.
 */
export const UserMessageItem = ({ attachments, branch, onEdit, text }: UserMessageItemProps) => {
  const strings = useAgentStrings();
  const { colors, message } = useAgentTheme();
  const { Attachment } = useComponentFactory();
  const { Edit } = useAIIcons();
  const composer = useContext(EditingComposerContext);
  const styles = message?.userMessage;
  const edit = onEdit && composer ? () => composer.startEditing(text, onEdit) : undefined;

  return (
    <View style={[defaultStyles.container, styles?.container]} testID="ai-user-message">
      {attachments.length > 0 ? (
        <View style={[defaultStyles.attachments, styles?.attachments]}>
          {attachments.map((attachment, index) => (
            <Attachment attachment={attachment} key={`${index}-${attachment.url ?? ""}`} role="user" />
          ))}
        </View>
      ) : null}
      {text !== "" ? (
        <View style={defaultStyles.row}>
          {edit ? (
            <Pressable
              accessibilityLabel={strings.edit}
              accessibilityRole="button"
              hitSlop={8}
              onPress={edit}
              style={({ pressed }) => [defaultStyles.editButton, { opacity: pressed ? 0.5 : 1 }, styles?.editButton]}
            >
              <Edit color={colors.grey} size={16} />
            </Pressable>
          ) : null}
          <View
            style={[
              defaultStyles.bubble,
              { backgroundColor: message?.userMessageBackground ?? USER_MESSAGE_BACKGROUND },
              styles?.bubble,
            ]}
          >
            <Text
              selectable
              style={[defaultStyles.text, { color: message?.userMessageText ?? USER_MESSAGE_TEXT }, styles?.text]}
            >
              {text}
            </Text>
          </View>
        </View>
      ) : null}
      {branch ? <AIBranchSwitcher {...branch} /> : null}
    </View>
  );
};

// The design tokens' default surface and text.
const USER_MESSAGE_BACKGROUND = "#EBEEF1";
const USER_MESSAGE_TEXT = "#1A1B25";

const defaultStyles = StyleSheet.create({
  // One under the other.
  attachments: { alignItems: "flex-end", gap: 8 },
  bubble: {
    borderRadius: 20,
    flexShrink: 1,
    paddingHorizontal: 16,
    paddingVertical: 10,
  },
  container: {
    alignItems: "flex-end",
    gap: 8,
    paddingStart: 48,
  },
  editButton: { padding: 4 },
  row: {
    alignItems: "flex-end",
    flexDirection: "row",
    gap: 4,
    maxWidth: "100%",
  },
  text: {
    fontSize: primitives.typographyFontSizeMd,
    lineHeight: primitives.typographyLineHeightRelaxed,
    writingDirection: I18nManager.isRTL ? "rtl" : "ltr",
  },
});
