<script setup lang="ts">
// 数据安全页：查看数据目录占用与单据概况，导出/导入备份，管理数据目录。
// 导入与设为默认数据目录均为暂存机制：重启应用后才生效。

import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import {
  ApiError,
  addDataDir,
  changeDataDir,
  exportBackup,
  getDataDirs,
  getDataInfo,
  importBackup,
  openDataDirWindow,
  pickDirectory,
  pickImportFile,
  probeDesktopActions,
  removeDataDir,
  saveBackupFile,
  setDefaultDataDir,
  type DataDirBinding,
  type DataInfo,
} from "../api";
import { useNetworkSettings } from "../network";

type LoadState = "loading" | "ready" | "error";
type Busy =
  | ""
  | "export"
  | "import-pick"
  | "import-confirm"
  | "dir-pick"
  | "dir-confirm";

const state = ref<LoadState>("loading");
const info = ref<DataInfo | null>(null);
const loadError = ref("");
const notice = ref("");
const actionError = ref("");
const busy = ref<Busy>("");
const desktopAvailable = ref(false);
const copied = ref(false);

const importPath = ref("");
const showImportConfirm = ref(false);
const newDirPath = ref("");
const showDirConfirm = ref(false);

const dataDirs = ref<DataDirBinding[]>([]);
const dataDirsDefault = ref("");
const dataDirsBusy = ref<"" | "add" | "open" | "default" | "remove">("");
const dataDirsNotice = ref("");
const dataDirsError = ref("");

const {
  network,
  loadError: networkLoadError,
  saving: savingPort,
  notice: networkNotice,
  error: networkError,
  envLocked,
  refresh: refreshNetwork,
  save: saveNetworkPort,
} = useNetworkSettings();
const portInput = ref("");

// 网络设置是共享状态：保存成功后把输入框同步为新的配置端口。
watch(network, (value) => {
  if (value !== null) {
    portInput.value = String(value.port);
  }
});

let copiedTimer: number | undefined;

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return "0 B";
  }
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index += 1;
  }
  return index === 0 ? `${Math.round(value)} B` : `${value.toFixed(1)} ${units[index]}`;
}

function formatBackupTime(value: string): string {
  if (value === "") {
    return "尚无自动备份";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  const pad = (n: number): string => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(
    date.getHours(),
  )}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

function dataDirSourceLabel(source: string): string {
  switch (source) {
    case "env":
      return "环境变量 ZTD_DATA_DIR";
    case "pointer":
      return "指针文件";
    case "default":
      return "平台默认";
    default:
      return source === "" ? "未知" : source;
  }
}

function errorMessage(err: unknown, fallback: string): string {
  return err instanceof ApiError ? err.message : fallback;
}

async function refreshInfo(): Promise<void> {
  const data = await getDataInfo();
  info.value = data;
}

async function refreshDataDirs(): Promise<void> {
  const data = await getDataDirs();
  dataDirs.value = data.dirs ?? [];
  dataDirsDefault.value = data.default ?? "";
}

async function load(): Promise<void> {
  state.value = "loading";
  loadError.value = "";
  notice.value = "";
  actionError.value = "";
  void refreshNetwork();
  try {
    const [data, desktop, dirs] = await Promise.all([getDataInfo(), probeDesktopActions(), getDataDirs()]);
    info.value = data;
    desktopAvailable.value = desktop;
    dataDirs.value = dirs.dirs ?? [];
    dataDirsDefault.value = dirs.default ?? "";
    state.value = "ready";
  } catch (err) {
    loadError.value = errorMessage(err, "读取数据概况失败，请稍后重试");
    state.value = "error";
  }
}

async function addDataDirectory(): Promise<void> {
  if (dataDirsBusy.value !== "" || !desktopAvailable.value) {
    return;
  }
  dataDirsBusy.value = "add";
  dataDirsNotice.value = "";
  dataDirsError.value = "";
  try {
    const picked = await pickDirectory("选择数据目录");
    if (!picked.ok || picked.path === "") {
      return;
    }
    await addDataDir(picked.path);
    await refreshDataDirs();
    dataDirsNotice.value = "已添加，可点「在新窗口打开」";
  } catch (err) {
    dataDirsError.value = errorMessage(err, "添加数据目录失败，请稍后重试");
  } finally {
    dataDirsBusy.value = "";
  }
}

async function openDataDirItem(item: DataDirBinding): Promise<void> {
  if (dataDirsBusy.value !== "") {
    return;
  }
  dataDirsBusy.value = "open";
  dataDirsNotice.value = "";
  dataDirsError.value = "";
  try {
    await openDataDirWindow(item.path);
    dataDirsNotice.value = item.in_use
      ? "该数据目录已在运行：已切换到它的已有窗口。"
      : "已打开新窗口。";
    await refreshDataDirs();
  } catch (err) {
    dataDirsError.value = errorMessage(err, "在新窗口打开数据目录失败，请稍后重试");
  } finally {
    dataDirsBusy.value = "";
  }
}

async function makeDefaultDataDir(item: DataDirBinding): Promise<void> {
  if (dataDirsBusy.value !== "") {
    return;
  }
  dataDirsBusy.value = "default";
  dataDirsNotice.value = "";
  dataDirsError.value = "";
  try {
    await setDefaultDataDir(item.path);
    await refreshDataDirs();
    dataDirsNotice.value = `已将 ${item.path} 设为默认数据目录。`;
  } catch (err) {
    dataDirsError.value = errorMessage(err, "设为默认数据目录失败，请稍后重试");
  } finally {
    dataDirsBusy.value = "";
  }
}

async function removeDataDirItem(item: DataDirBinding): Promise<void> {
  if (dataDirsBusy.value !== "") {
    return;
  }
  dataDirsBusy.value = "remove";
  dataDirsNotice.value = "";
  dataDirsError.value = "";
  try {
    await removeDataDir(item.path);
    await refreshDataDirs();
    dataDirsNotice.value = "已移除该数据目录的绑定（不会删除数据文件）。";
  } catch (err) {
    dataDirsError.value = errorMessage(err, "移除数据目录绑定失败，请稍后重试");
  } finally {
    dataDirsBusy.value = "";
  }
}

async function savePort(): Promise<void> {
  await saveNetworkPort(portInput.value);
}

async function copyDataDir(): Promise<void> {
  const value = info.value?.data_dir ?? "";
  if (value === "") {
    return;
  }
  try {
    await navigator.clipboard.writeText(value);
    copied.value = true;
    if (copiedTimer !== undefined) {
      window.clearTimeout(copiedTimer);
    }
    copiedTimer = window.setTimeout(() => {
      copied.value = false;
      copiedTimer = undefined;
    }, 1500);
  } catch {
    actionError.value = "复制失败，请手动选中路径复制。";
  }
}

async function doExport(): Promise<void> {
  if (busy.value !== "") {
    return;
  }
  busy.value = "export";
  notice.value = "";
  actionError.value = "";
  try {
    const backup = await exportBackup();
    if (desktopAvailable.value) {
      const result = await saveBackupFile(backup.filename, backup.blob);
      notice.value = result.saved
        ? `备份已保存：${backup.filename}（包含全部单据、设置与自定义字体）。`
        : "已取消导出。";
    } else {
      const url = URL.createObjectURL(backup.blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = backup.filename;
      link.rel = "noopener";
      document.body.appendChild(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      notice.value = `已导出备份：${backup.filename}（包含全部单据、设置与自定义字体）。`;
    }
  } catch (err) {
    actionError.value = errorMessage(err, "导出备份失败，请稍后重试");
  } finally {
    busy.value = "";
  }
}

async function chooseImport(): Promise<void> {
  if (busy.value !== "" || !desktopAvailable.value) {
    return;
  }
  busy.value = "import-pick";
  notice.value = "";
  actionError.value = "";
  try {
    const picked = await pickImportFile();
    if (!picked.ok || picked.path === "") {
      return;
    }
    importPath.value = picked.path;
    showImportConfirm.value = true;
  } catch (err) {
    actionError.value = errorMessage(err, "选择备份文件失败，请稍后重试");
  } finally {
    busy.value = "";
  }
}

function cancelImport(): void {
  if (busy.value !== "") {
    return;
  }
  importPath.value = "";
  showImportConfirm.value = false;
}

async function confirmImport(): Promise<void> {
  if (busy.value !== "" || importPath.value === "") {
    return;
  }
  busy.value = "import-confirm";
  actionError.value = "";
  const pendingPath = importPath.value;
  try {
    await importBackup(pendingPath);
  } catch (err) {
    actionError.value = errorMessage(err, "导入备份失败，请稍后重试");
    busy.value = "";
    return;
  }
  showImportConfirm.value = false;
  importPath.value = "";
  notice.value = `备份已校验并暂存：${pendingPath}。重启应用后生效；当前数据会在重启时自动备份。`;
  try {
    await refreshInfo();
  } catch {
    notice.value += "（数据概况刷新失败，可点右上角「刷新」重试。）";
  } finally {
    busy.value = "";
  }
}

async function chooseDataDir(): Promise<void> {
  if (busy.value !== "" || !desktopAvailable.value) {
    return;
  }
  busy.value = "dir-pick";
  notice.value = "";
  actionError.value = "";
  try {
    const picked = await pickDirectory("选择数据目录");
    if (!picked.ok || picked.path === "") {
      return;
    }
    newDirPath.value = picked.path;
    showDirConfirm.value = true;
  } catch (err) {
    actionError.value = errorMessage(err, "选择数据目录失败，请稍后重试");
  } finally {
    busy.value = "";
  }
}

function cancelChangeDir(): void {
  if (busy.value !== "") {
    return;
  }
  newDirPath.value = "";
  showDirConfirm.value = false;
}

async function confirmChangeDir(): Promise<void> {
  if (busy.value !== "" || newDirPath.value === "") {
    return;
  }
  busy.value = "dir-confirm";
  actionError.value = "";
  const target = newDirPath.value;
  try {
    await changeDataDir(target);
    showDirConfirm.value = false;
    newDirPath.value = "";
    notice.value = `数据目录已设为默认：${target}。重启应用后生效。`;
  } catch (err) {
    actionError.value = errorMessage(err, "设为默认数据目录失败，请稍后重试");
  } finally {
    busy.value = "";
  }
}

onMounted(() => {
  void load();
});

onBeforeUnmount(() => {
  if (copiedTimer !== undefined) {
    window.clearTimeout(copiedTimer);
  }
});
</script>

<template>
  <section class="panel data-safety">
    <header class="panel-head data-safety-head">
      <div>
        <h2>数据安全</h2>
        <p class="panel-sub">
          查看数据占用，管理网络端口，导出/导入备份或管理数据目录；端口修改、导入与设为默认均需重启应用后生效。
        </p>
      </div>
      <button
        type="button"
        class="btn btn-small"
        :disabled="busy !== ''"
        @click="load"
      >
        {{ state === "loading" ? "读取中…" : "刷新" }}
      </button>
    </header>

    <p v-if="info?.pending_import" class="list-notice data-pending">
      存在待应用的导入备份：重启应用后生效，当前数据会先自动备份。
    </p>
    <p v-if="notice !== ''" class="list-notice">{{ notice }}</p>
    <p v-if="actionError !== ''" class="form-error">{{ actionError }}</p>

    <div v-if="state === 'loading'" class="state-panel">
      <p>正在读取数据概况…</p>
    </div>

    <div v-else-if="state === 'error'" class="state-panel is-error">
      <p class="state-title">无法读取数据概况</p>
      <p>{{ loadError }}</p>
      <div class="state-actions">
        <button type="button" class="btn btn-primary" @click="load">重试</button>
      </div>
    </div>

    <div v-else-if="info" class="data-safety-layout">
      <section class="settings-block data-info">
        <h3>数据概况</h3>
        <dl class="data-info-grid">
          <div class="data-info-item data-info-path">
            <dt>数据目录</dt>
            <dd>
              <span class="data-dir-path" :title="info.data_dir">{{ info.data_dir }}</span>
              <button type="button" class="btn btn-small" @click="copyDataDir">
                {{ copied ? "已复制" : "复制" }}
              </button>
            </dd>
          </div>
          <div class="data-info-item">
            <dt>目录来源</dt>
            <dd>{{ dataDirSourceLabel(info.data_dir_source) }}</dd>
          </div>
          <div class="data-info-item">
            <dt>数据库大小</dt>
            <dd>{{ formatBytes(info.db_bytes) }}</dd>
          </div>
          <div class="data-info-item">
            <dt>配置大小</dt>
            <dd>{{ formatBytes(info.config_bytes) }}</dd>
          </div>
          <div class="data-info-item">
            <dt>字体大小</dt>
            <dd>{{ formatBytes(info.fonts_bytes) }}</dd>
          </div>
          <div class="data-info-item">
            <dt>合计占用</dt>
            <dd>{{ formatBytes(info.total_bytes) }}</dd>
          </div>
          <div class="data-info-item">
            <dt>单据数</dt>
            <dd>{{ info.slip_count }} 有效 · {{ info.voided_count }} 已作废</dd>
          </div>
          <div class="data-info-item">
            <dt>schema 版本</dt>
            <dd>v{{ info.schema_version }}</dd>
          </div>
          <div class="data-info-item">
            <dt>程序版本</dt>
            <dd>{{ info.app_version }}</dd>
          </div>
          <div class="data-info-item">
            <dt>上次自动备份</dt>
            <dd>{{ formatBackupTime(info.last_backup_at) }}</dd>
          </div>
        </dl>
        <p class="panel-sub data-backup-dir">
          自动备份目录：<span class="mono">{{ info.backup_dir }}</span>
        </p>
      </section>

      <div class="data-actions">
        <section class="settings-block data-dir-manager">
          <h3>数据目录管理</h3>
          <p class="panel-sub">
            管理已绑定的数据目录：每个数据目录 = 一套数据；同一目录不能双开，只唤起原窗口，不同目录可各开一个窗口并存。
          </p>
          <p class="panel-sub">
            当前窗口数据目录：<span class="mono data-dir-current">{{ info.data_dir }}</span>
          </p>
          <p v-if="dataDirsDefault !== ''" class="panel-sub">
            默认数据目录：<span class="mono data-dir-default-path">{{ dataDirsDefault }}</span>
          </p>
          <p v-if="dataDirsError !== ''" class="form-error">{{ dataDirsError }}</p>
          <p v-if="dataDirsNotice !== ''" class="list-notice">{{ dataDirsNotice }}</p>
          <div class="data-block-actions">
            <button
              type="button"
              class="btn data-dir-add"
              :disabled="dataDirsBusy !== '' || !desktopAvailable"
              :title="desktopAvailable ? '' : '仅在桌面窗口可用'"
              @click="addDataDirectory"
            >
              {{ dataDirsBusy === "add" ? "正在选择…" : "添加数据目录…" }}
            </button>
          </div>
          <ul class="data-dir-list">
            <li v-for="item in dataDirs" :key="item.path" class="data-dir-item">
              <span class="mono data-dir-item-path">{{ item.path }}</span>
              <span v-if="item.is_current" class="data-dir-badge data-dir-current-badge">当前</span>
              <span v-if="item.is_default" class="data-dir-badge data-dir-default-badge">默认</span>
              <span v-if="item.in_use" class="data-dir-running">运行中</span>
              <button
                type="button"
                class="btn btn-small data-dir-open"
                :disabled="dataDirsBusy !== ''"
                @click="openDataDirItem(item)"
              >
                在新窗口打开
              </button>
              <button
                type="button"
                class="btn btn-small data-dir-default"
                :disabled="dataDirsBusy !== ''"
                @click="makeDefaultDataDir(item)"
              >
                设为默认
              </button>
              <button
                type="button"
                class="btn btn-small data-dir-remove"
                :disabled="dataDirsBusy !== '' || item.is_current"
                @click="removeDataDirItem(item)"
              >
                移除绑定
              </button>
            </li>
          </ul>
          <p v-if="dataDirs.length === 0" class="field-tip">尚无已绑定的数据目录。</p>
          <p class="field-tip">
            移除绑定只删绑定，不删数据文件。同一数据目录不能双开：已运行时点「在新窗口打开」只唤起该目录的已有窗口。
          </p>
        </section>

        <section class="settings-block network-settings">
          <h3>网络设置</h3>
          <p class="panel-sub">
            手机扫码填单使用固定端口；修改端口后需重启应用生效，已打印的二维码海报会失效。
          </p>
          <p v-if="networkLoadError !== ''" class="form-error">{{ networkLoadError }}</p>
          <template v-else-if="network">
            <div class="network-port-current">
              <span>配置端口 <strong>{{ network.port }}</strong></span>
              <span>当前生效端口 <strong>{{ network.effective_port }}</strong></span>
              <span v-if="network.restart_required" class="network-restart-pending">重启后生效</span>
            </div>
            <p class="network-port-source">
              端口来源：{{
                network.port_source === "env"
                  ? "环境变量 ZTD_HTTP_PORT（env）"
                  : "配置文件（config）"
              }}
              <template v-if="network.port_source === 'env'">
                ；当前端口由环境变量 ZTD_HTTP_PORT 指定，界面不可修改。
              </template>
            </p>
            <div class="network-port-control">
              <label class="network-port-field">
                <span>端口（1024–65535）</span>
                <input
                  v-model="portInput"
                  class="network-port-input"
                  type="number"
                  min="1024"
                  max="65535"
                  step="1"
                  inputmode="numeric"
                  :disabled="envLocked || savingPort"
                />
              </label>
              <button
                type="button"
                class="btn btn-primary network-port-save"
                :disabled="envLocked || savingPort"
                @click="savePort"
              >
                {{ savingPort ? "保存中…" : "保存端口" }}
              </button>
            </div>
            <p v-if="networkNotice !== ''" class="network-restart-hint">{{ networkNotice }}</p>
            <p v-if="networkError !== ''" class="form-error network-port-error">{{ networkError }}</p>
          </template>
        </section>

        <section class="settings-block export-backup">
          <h3>导出备份</h3>
          <p class="panel-sub">
            备份包含全部单据、设置与自定义字体，是明文 zip 文件，可保存到 U 盘或网盘。
          </p>
          <div class="data-block-actions">
            <button
              type="button"
              class="btn btn-primary"
              :disabled="busy !== ''"
              @click="doExport"
            >
              {{ busy === "export" ? "正在导出…" : "导出备份" }}
            </button>
          </div>
          <p v-if="!desktopAvailable" class="field-tip">
            无桌面窗口时将直接下载备份文件。
          </p>
        </section>

        <section class="settings-block import-backup">
          <h3>导入备份</h3>
          <p class="panel-sub">
            从备份 zip 恢复数据；导入前会校验文件，重启应用后覆盖当前数据，并先自动备份当前数据。
          </p>
          <div class="data-block-actions">
            <button
              type="button"
              class="btn"
              :disabled="busy !== '' || !desktopAvailable"
              :title="desktopAvailable ? '' : '仅在桌面窗口可用'"
              @click="chooseImport"
            >
              {{ busy === "import-pick" ? "正在选择…" : "选择备份文件" }}
            </button>
          </div>
          <p v-if="!desktopAvailable" class="field-tip">
            仅在桌面窗口可用；也可直接调用 API 导入。
          </p>
          <div v-if="showImportConfirm" class="data-confirm">
            <p class="data-confirm-title">确认导入备份？</p>
            <p class="data-confirm-text">
              将导入 <span class="mono">{{ importPath }}</span
              >。导入会覆盖当前数据（重启应用后生效），重启时会先在自动备份目录备份当前数据；请确认这是本应用导出的有效备份。
            </p>
            <div class="data-block-actions">
              <button
                type="button"
                class="btn btn-primary"
                :disabled="busy !== ''"
                @click="confirmImport"
              >
                {{ busy === "import-confirm" ? "正在导入…" : "确认导入" }}
              </button>
              <button type="button" class="btn" :disabled="busy !== ''" @click="cancelImport">
                取消
              </button>
            </div>
          </div>
        </section>

        <section class="settings-block change-data-dir">
          <h3>设为默认数据目录</h3>
          <p class="panel-sub">
            当前目录：<span class="mono data-current-dir">{{ info.data_dir }}</span>
          </p>
          <p class="panel-sub">
            无参数启动时使用默认数据目录。选择空文件夹 = 新建一套数据（适合另一个单位）；已有数据的文件夹 = 接管使用。设为默认后重启应用生效。
          </p>
          <p v-if="info.data_dir_source === 'env'" class="field-tip">
            当前目录由环境变量 ZTD_DATA_DIR 指定，设为默认数据目录不会生效。
          </p>
          <div class="data-block-actions">
            <button
              type="button"
              class="btn"
              :disabled="busy !== '' || !desktopAvailable"
              :title="desktopAvailable ? '' : '仅在桌面窗口可用'"
              @click="chooseDataDir"
            >
              {{ busy === "dir-pick" ? "正在选择…" : "选择文件夹" }}
            </button>
          </div>
          <p v-if="!desktopAvailable" class="field-tip">
            仅在桌面窗口可用；也可直接调用 API 设为默认。
          </p>
          <div v-if="showDirConfirm" class="data-confirm">
            <p class="data-confirm-title">确认设为默认数据目录？</p>
            <p class="data-confirm-text">
              将把 <span class="mono">{{ newDirPath }}</span
              > 设为默认数据目录。空文件夹会新建一套空数据；已有数据的文件夹会被接管。当前数据不会自动迁移，如需保留请先导出备份。重启应用后生效。
            </p>
            <div class="data-block-actions">
              <button
                type="button"
                class="btn btn-primary"
                :disabled="busy !== ''"
                @click="confirmChangeDir"
              >
                {{ busy === "dir-confirm" ? "正在设置…" : "确认设为默认" }}
              </button>
              <button
                type="button"
                class="btn"
                :disabled="busy !== ''"
                @click="cancelChangeDir"
              >
                取消
              </button>
            </div>
          </div>
        </section>
      </div>
    </div>
  </section>
</template>
