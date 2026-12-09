// The native halves of the libraries the views use, as each library ships them for Jest.
require("react-native-gesture-handler/jestSetup");
require("react-native-reanimated").setUpTests();

jest.mock("react-native-safe-area-context", () => require("react-native-safe-area-context/jest/mock").default);
jest.mock("react-native-keyboard-controller", () => require("react-native-keyboard-controller/jest"));

// Gesture handler asks Worklets for the UI runtime when it loads, which Worklets' web build, the
// one Jest runs, refuses. Nothing here runs on the UI runtime.
jest.mock("react-native-worklets", () => ({
  ...jest.requireActual("react-native-worklets"),
  getUIRuntimeHolder: () => ({}),
}));
