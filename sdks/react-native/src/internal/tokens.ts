import { Platform } from "react-native";

// The design tokens of Stream's chat SDKs that the views read, as stream-chat-react-native's
// generated `StreamTokens.{ios,android}.ts` have them: iOS's type is a size larger.
const fontSizes = Platform.select({
  ios: { xxs: 12, xs: 13, sm: 15, md: 17, lg: 20 },
  default: { xxs: 10, xs: 12, sm: 14, md: 16, lg: 18 },
});

export const primitives = {
  radiusMd: 8,
  radiusLg: 12,
  radiusXl: 16,
  spacingXxs: 4,
  spacingXs: 8,
  spacingSm: 12,
  spacingMd: 16,
  spacingXl: 24,
  typographyFontSizeXxs: fontSizes.xxs,
  typographyFontSizeXs: fontSizes.xs,
  typographyFontSizeSm: fontSizes.sm,
  typographyFontSizeMd: fontSizes.md,
  typographyFontSizeLg: fontSizes.lg,
  typographyLineHeightTight: 16,
  typographyLineHeightNormal: 20,
  typographyLineHeightRelaxed: 24,
} as const;
