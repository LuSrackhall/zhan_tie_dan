<script setup lang="ts">
import type { Slip } from "../api";
import { amountDisplay, fieldLabel, formatTime, sourceLabel, statusLabel } from "../format";
import Stamp from "./Stamp.vue";

defineProps<{
  slip: Slip;
  selected: boolean;
  confirming: boolean;
  voiding: boolean;
}>();
const emit = defineEmits<{
  (e: "select", slip: Slip): void;
  (e: "open", slip: Slip): void;
  (e: "ask-void", slip: Slip): void;
  (e: "cancel-void"): void;
  (e: "confirm-void", slip: Slip): void;
}>();
</script>

<template>
  <li
    class="slip-row"
    :class="{ 'is-selected': selected, 'is-voided': slip.status === 'voided' }"
    tabindex="0"
    :aria-current="selected ? 'true' : undefined"
    @click="emit('select', slip)"
    @dblclick="emit('open', slip)"
    @keydown.enter.prevent="emit('select', slip)"
  >
    <div class="row-main">
      <p class="row-summary" :title="slip.summary">{{ slip.summary }}</p>
      <div class="row-amount">
        <span class="amount-lower">{{ slip.amount_cents === undefined ? "—" : amountDisplay(slip.amount_cents) }}</span>
        <span v-if="slip.amount_upper" class="amount-upper" :title="slip.amount_upper">
          {{ slip.amount_upper }}
        </span>
      </div>
      <span class="row-chevron" aria-hidden="true">
        查看<span v-if="slip.status !== 'voided'" class="row-chevron-arrow">›</span>
      </span>
    </div>
    <div class="row-meta">
      <span class="mono row-id">{{ slip.id }}</span>
      <span>{{ fieldLabel(slip.fields, "handler", "经办人") }}：{{ slip.handler }}</span>
      <span class="mono">{{ slip.slip_date ?? "—" }}</span>
      <span class="row-source">{{ sourceLabel(slip.source) }}</span>
      <span class="row-created">创建 {{ formatTime(slip.created_at) }}</span>
      <span class="template-tag">{{ slip.template_name || slip.template_id }}</span>
      <Stamp :tone="slip.status === 'voided' ? 'voided' : 'valid'">
        {{ statusLabel(slip.status) }}
      </Stamp>
      <span v-if="slip.voided_at" class="voided-at">{{ formatTime(slip.voided_at) }} 作废</span>
    </div>
    <div class="row-actions" :class="{ 'is-open': confirming }" @click.stop @dblclick.stop @keydown.stop>
      <template v-if="confirming">
        <span class="confirm-text">确认作废？</span>
        <button
          type="button"
          class="btn btn-small btn-danger"
          :disabled="voiding"
          @click="emit('confirm-void', slip)"
        >
          {{ voiding ? "正在作废…" : "确认作废" }}
        </button>
        <button type="button" class="btn btn-small" :disabled="voiding" @click="emit('cancel-void')">
          取消
        </button>
      </template>
      <template v-else>
        <button
          v-if="slip.status === 'active'"
          type="button"
          class="btn btn-small btn-danger row-void-btn"
          :disabled="voiding"
          @click="emit('ask-void', slip)"
        >
          作废
        </button>
        <button type="button" class="btn btn-small row-open-btn" @click="emit('open', slip)">
          {{ slip.status === "voided" ? "查看" : "打开" }}
        </button>
      </template>
    </div>
  </li>
</template>
