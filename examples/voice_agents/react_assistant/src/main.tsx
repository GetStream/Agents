import { createRoot } from "react-dom/client";
import "@openuidev/react-ui/components.css";
import "@stream-io/stream-agents-react/styles.css";

import { App } from "./App";
import { applyBrandProfile, storedBrandProfile } from "./brandTheme";
import { applyTheme, storedTheme } from "./layout";
import "./styles.css";

const theme = storedTheme();
if (theme) applyTheme(theme);
applyBrandProfile(storedBrandProfile());

// No StrictMode: it runs every effect twice in development, and signing in connects Stream Chat
// as the user once.
createRoot(document.getElementById("root")!).render(<App />);
