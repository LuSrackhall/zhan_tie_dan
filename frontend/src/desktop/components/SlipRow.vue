<script setup lang="ts">
import type { Slip } from "../api";
import { amountDisplay, fieldLabel, formatTime, statusLabel } from "../format";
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
  (e: "navigate", slip: Slip, direction: -1 | 1): void;
  (e: "ask-void", slip: Slip): void;
  (e: "cancel-void"): void;
  (e: "confirm-void", slip: Slip): void;
  (e: "ask-switch", slip: Slip): void;
}>();
</script>

<template>
  <li
    class="slip-row"
    :class="{ 'is-selected': selected, 'is-voided': slip.status === 'voided' }"
    tabindex="0"
    :aria-current="selected ? 'true' : undefined"
    :data-slip-id="slip.id"
    @click="emit('select', slip)"
    @dblclick="emit('open', slip)"
    @keydown.enter.prevent="emit('open', slip)"
    @keydown.down.prevent="emit('navigate', slip, 1)"
    @keydown.up.prevent="emit('navigate', slip, -1)"
  >
    <div class="row-cell row-cell-date">
      <span class="row-date">{{ slip.slip_date ?? "—" }}</span>
      <span class="row-created" :title="'创建 ' + formatTime(slip.created_at)">创建 {{ formatTime(slip.created_at) }}</span>
    </div>
    <div class="row-cell row-cell-summary">
      <p class="row-summary" :title="slip.summary">{{ slip.summary }}</p>
      <span class="mono row-id">{{ slip.id }}</span>
    </div>
    <div class="row-cell row-cell-amount">
      <span class="amount-lower" :title="slip.amount_upper || undefined">
        {{ slip.amount_cents === undefined ? "—" : amountDisplay(slip.amount_cents) }}
      </span>
    </div>
    <div class="row-cell row-cell-handler">
      <span class="cell-label">{{ fieldLabel(slip.fields, "handler", "经办人") }}</span>
      <span class="row-handler-value">{{ slip.handler }}</span>
    </div>
    <div class="row-cell row-cell-template">
      <span class="template-tag">{{ slip.template_name || slip.template_id }}</span>
    </div>
    <div class="row-cell row-cell-status">
      <Stamp :tone="slip.status === 'voided' ? 'voided' : 'valid'">
        {{ statusLabel(slip.status) }}
      </Stamp>
    </div>
    <div class="row-cell row-cell-actions" :class="{ 'is-open': confirming }" @click.stop @dblclick.stop @keydown.stop>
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
        <button
          v-if="slip.status === 'active' && slip.switchable_templates.length > 0"
          type="button"
          class="btn btn-small row-switch-btn"
          @click="emit('ask-switch', slip)"
        >
          换样式
        </button>
        <button type="button" class="btn btn-small row-open-btn" @click="emit('open', slip)">
          {{ slip.status === "voided" ? "查看" : "打开" }}
        </button>
        <span class="row-chevron" aria-hidden="true">
          查看<span v-if="slip.status !== 'voided'" class="row-chevron-arrow">›</span>
        </span>
      </template>
    </div>
  </li>
</template>
