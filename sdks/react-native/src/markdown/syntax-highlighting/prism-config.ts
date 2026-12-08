// Turns off the worker message handler Prism installs when it loads, as react-syntax-highlighter
// would in a browser: React Native has no workers for it to listen to.
(globalThis as { Prism?: unknown }).Prism = { disableWorkerMessageHandler: true };

export {};
