import { KeyboardController } from "react-native-keyboard-controller";

export { KeyboardStickyView, useKeyboardHandler } from "react-native-keyboard-controller";

export const dismissKeyboard = (): Promise<void> => KeyboardController.dismiss();

export const keyboardHeight = () => KeyboardController.state()?.height ?? 0;
