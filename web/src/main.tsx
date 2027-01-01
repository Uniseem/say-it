import "@astryxdesign/core/reset.css";
import "@astryxdesign/core/astryx.css";
import { Theme } from "@astryxdesign/core/theme";
import { themes, defaultThemeSlug } from "./astryx-themes";
import { createRoot } from "react-dom/client";
import Login from "./Login";
import App from "./App";
createRoot(document.getElementById("root")!).render(
  <Theme theme={themes[defaultThemeSlug]}>
    {sessionStorage.token ? <App /> : <Login />}
  </Theme>,
);
