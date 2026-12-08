<script setup lang="ts">
// 印章式状态标记：圆角 4px + 细边框 + 字距；作废为朱红并略微倾斜。
withDefaults(defineProps<{ tone?: "valid" | "voided" }>(), { tone: "valid" });
</script>

<template>
  <span class="stamp" :class="`is-${tone}`"><slot /></span>
</template>
