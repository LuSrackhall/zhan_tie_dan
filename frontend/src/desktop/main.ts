// 必须最先导入：为旧 WebKit 安装 Promise.withResolvers 垫片（pdf.js 6.x 依赖）。
import "../polyfills";
import { createApp } from "vue";
import "../styles/base.css";
import "../styles/desktop.css";
import App from "./App.vue";

createApp(App).mount("#app");
