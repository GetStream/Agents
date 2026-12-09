module.exports = {
  preset: "@react-native/jest-preset",
  resolver: "<rootDir>/jest.resolver.js",
  modulePaths: ["<rootDir>/node_modules"],
  setupFiles: ["<rootDir>/tests/setup.js"],
  setupFilesAfterEnv: ["<rootDir>/tests/setupAfterEnv.ts"],
  testMatch: ["<rootDir>/tests/**/*.test.ts", "<rootDir>/tests/**/*.test.tsx"],
  // Compiled for Jest as Metro compiles them for an app: React Native libraries, and the code
  // highlighter with refractor and the ES-module-only packages under it.
  transformIgnorePatterns: [
    "node_modules/(?!((jest-)?react-native[^/]*|@react-native(-community)?|@legendapp|@shopify|victory-native|@a2ui|react-syntax-highlighter|refractor|hastscript|hast-util-[^/]+|property-information|space-separated-tokens|comma-separated-tokens|parse-entities|character-[^/]+|decode-named-character-reference|is-(alphanumerical|alphabetical|decimal|hexadecimal))/)",
  ],
};
