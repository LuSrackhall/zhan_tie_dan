<script setup lang="ts">
// A4 竖版扫码海报：打印出来贴墙用。@media print 只输出这张海报。

defineProps<{
  qrSrc: string;
  url: string;
  templateName: string;
}>();
</script>

<template>
  <article class="qr-poster">
    <p class="qr-poster-org">原始凭证粘贴单</p>
    <h2 class="qr-poster-title">原始凭证粘贴单 · 手机扫码填单</h2>
    <div class="qr-poster-frame">
      <img v-if="qrSrc !== ''" class="qr-poster-code" :src="qrSrc" alt="手机扫码填单二维码" />
    </div>
    <p class="qr-poster-url">{{ url }}</p>
    <p class="qr-poster-hint">手机与电脑连接同一 Wi-Fi 后扫码</p>
    <p class="qr-poster-template">
      当前模板：<strong>{{ templateName }}</strong>
    </p>
  </article>
</template>
