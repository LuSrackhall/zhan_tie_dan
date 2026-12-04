<script setup lang="ts">
import MobileEntry from "./components/MobileEntry.vue";
// 脚手架占位页：桌面端界面（新建/预览/列表）将在 ps-desktop-ui 任务中实现；
// 本页先提供局域网二维码入口（ps-qr），扫码可打开手机填单页 /m。
</script>

<template>
  <main>
    <section class="placeholder">
      <h1>粘贴单</h1>
      <p>桌面端占位页 · 脚手架已就绪</p>
      <p>Wails v3 + Vue 3 + go:embed</p>
    </section>
    <MobileEntry />
  </main>
</template>
