// Expo's config plugin helpers, from the `expo` this package sees, which is the app's when the
// package is installed in it. A package linked into the app from elsewhere, such as a workspace's,
// sees no `expo` where it is: then they come from the app being configured, where Expo's CLI runs.
const fromPackage = () => {
  try {
    return require.resolve("expo/config-plugins");
  } catch {
    return undefined;
  }
};

module.exports = require(fromPackage() ?? require.resolve("expo/config-plugins", { paths: [process.cwd()] }));
