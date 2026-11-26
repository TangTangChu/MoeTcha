import { createApp } from "vue";
import { AnriUI } from "anri-ui";

import App from "./App.vue";
import { router } from "./router";
import { initTheme } from "./stores/ui";
import "./style.css";

initTheme();

createApp(App).use(router).use(AnriUI).mount("#app");
