module.exports = {
  dependency: {
    platforms: {
      android: {
        packageImportPath: "import io.getstream.agents.reactnative.StreamAgentsPackage;",
        packageInstance: "new StreamAgentsPackage()",
        // A custom CMakeLists, needed to compile the hand-written StreamAgentsPerfText shadow node
        // next to the codegen output. Listing the descriptors replaces the ones autolinking would
        // detect; codegen generates none of its own here (the component is `interfaceOnly`).
        cmakeListsPath: "src/main/jni/CMakeLists.txt",
        componentDescriptors: ["StreamAgentsPerfTextComponentDescriptor"],
      },
    },
  },
};
