import { type CodegenTypes, codegenNativeComponent, type ViewProps } from "react-native";

export type ColorRange = {
  start: CodegenTypes.Int32;
  end: CodegenTypes.Int32;
  color: CodegenTypes.Int32; // processed to Android int on JS side
};

export interface NativeProps extends ViewProps {
  text: string;
  colorRanges?: ReadonlyArray<ColorRange>;
  fontSize?: CodegenTypes.Float;
  fontFamily?: string;
  lineHeight?: CodegenTypes.Float;
}

// Applying interfaceOnly is extremely important, as we are going to
// override some of the codegen-generated code within our C++ bindings
// and without it it won't compile as there will be naming collisions.
// This essentially allows the compiler to pick the interface that's
// defined first (which we make sure is ours within CMakeLists.txt) and
// stick with that, ignoring anything else.
export default codegenNativeComponent<NativeProps>("StreamAgentsPerfText", {
  // The view only exists on Android. Without this, iOS codegen registers the component and the app
  // fails to link on the missing class.
  excludedPlatforms: ["iOS"],
  interfaceOnly: true,
});
