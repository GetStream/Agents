import type { SourcePart } from "@stream-io/stream-agents/chat";
import { Linking, Pressable, ScrollView, StyleSheet, Text, View } from "react-native";

import { primitives } from "../internal/tokens";
import { useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";

// The host of a web address, without `www.`. React Native's `URL` has no `hostname`, so it is read
// from the text; anything else shows as it is.
const hostOf = (url: string) => /^[a-z][a-z\d+.-]*:\/\/(?:[^/?#@]*@)?([^/?#:]+)/i.exec(url)?.[1]?.replace(/^www\./i, "") ?? url;

// Only a web page opens: a link such as `javascript:` shows without one.
const isWebUrl = (url: string) => /^https?:\/\//i.test(url);

export type SourcesRowProps = {
  readonly sources: readonly SourcePart[];
};

/** The pages a reply cites, each a chip with its title and site, in a row that scrolls. Only web pages open. */
export const SourcesRow = ({ sources }: SourcesRowProps) => {
  const strings = useAgentStrings();
  const { colors, message } = useAgentTheme();
  const styles = message?.sources;
  if (!sources.length) return null;
  return (
    <ScrollView
      accessibilityLabel={strings.sources}
      contentContainerStyle={[defaultStyles.container, styles?.container]}
      horizontal
      showsHorizontalScrollIndicator={false}
      testID="ai-sources"
    >
      {sources.map((source) => {
        const host = hostOf(source.url);
        const content = (
          <>
            <Text numberOfLines={1} style={[defaultStyles.title, { color: colors.black }, styles?.title]}>
              {source.title || host}
            </Text>
            <Text numberOfLines={1} style={[defaultStyles.host, { color: colors.grey }, styles?.host]}>
              {host}
            </Text>
          </>
        );
        const itemStyle = [defaultStyles.item, { borderColor: colors.grey_gainsboro }, styles?.item];
        return isWebUrl(source.url) ? (
          <Pressable
            accessibilityHint={source.citation}
            accessibilityRole="link"
            key={source.id}
            onPress={() => {
              Linking.openURL(source.url).catch(() => undefined);
            }}
            style={({ pressed }) => [itemStyle, { opacity: pressed ? 0.7 : 1 }]}
          >
            {content}
          </Pressable>
        ) : (
          <View accessibilityHint={source.citation} accessible key={source.id} style={itemStyle}>
            {content}
          </View>
        );
      })}
    </ScrollView>
  );
};

const defaultStyles = StyleSheet.create({
  container: { gap: 8 },
  host: { fontSize: primitives.typographyFontSizeXs },
  item: {
    borderRadius: 12,
    borderWidth: 1,
    maxWidth: 220,
    paddingHorizontal: 10,
    paddingVertical: 6,
  },
  title: { fontSize: primitives.typographyFontSizeSm, fontWeight: "600" },
});
