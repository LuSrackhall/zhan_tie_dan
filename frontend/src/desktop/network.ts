// 网络设置的共享状态：数据安全页与手机扫码海报页共用同一份端口数据与保存逻辑。
// 修改端口需要「重启此工作目录业务服务」生效；确认文案必须明确提示已打印的二维码海报会失效。

import { computed, ref } from "vue";
import {
  ApiError,
  getNetworkSettings,
  setNetworkMdns,
  setNetworkPort,
  type NetworkSettings,
} from "./api";

/** 端口合法范围；与 internal/config 的校验保持一致。 */
export const NETWORK_PORT_MIN = 1024;
export const NETWORK_PORT_MAX = 65535;

/** 修改端口前的确认文案（验收依赖「已打印的二维码海报将失效」这句话）。 */
export function portChangeConfirmText(port: number): string {
  return `确定将端口修改为 ${port} 吗？修改后已打印的二维码海报将失效；重启此工作目录业务服务后请重新打印二维码海报。`;
}

/** mDNS 广播启动失败时的提示文案：原因 + 可回退 IP 地址。 */
export function mdnsFailureNotice(errMsg: string): string {
  const reason = errMsg.trim() !== "" ? errMsg.trim() : "广播未在运行";
  return `mDNS 广播启动失败：${reason}，可关闭开关回退 IP 地址。`;
}

function networkErrorMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    if (err.code === "invalid_port") {
      return "端口无效：请输入 1024–65535 之间的整数。";
    }
    if (err.code === "env_override") {
      return "当前端口由环境变量 ZTD_HTTP_PORT 指定，无法在界面修改。";
    }
    if (err.message !== "") {
      return err.message;
    }
  }
  return fallback;
}

const network = ref<NetworkSettings | null>(null);
const loadError = ref("");
const saving = ref(false);
const mdnsSaving = ref(false);
const notice = ref("");
const error = ref("");

const envLocked = computed(() => network.value?.port_source === "env");

const mdnsFailure = computed(() =>
  network.value?.mdns && !network.value.mdns_active
    ? mdnsFailureNotice(network.value.mdns_error)
    : "",
);

async function refresh(): Promise<void> {
  loadError.value = "";
  try {
    network.value = await getNetworkSettings();
  } catch (err) {
    loadError.value = networkErrorMessage(err, "读取网络设置失败，请稍后重试");
  }
}

/**
 * 保存端口；portInput 为界面输入框的原始字符串。
 * 返回 true 表示保存成功；校验失败、用户取消或请求失败时返回 false。
 */
async function save(portInput: string): Promise<boolean> {
  if (network.value === null || saving.value || envLocked.value) {
    return false;
  }
  const port = Number(portInput);
  if (!Number.isInteger(port) || port < NETWORK_PORT_MIN || port > NETWORK_PORT_MAX) {
    error.value = "端口无效：请输入 1024–65535 之间的整数。";
    return false;
  }
  error.value = "";
  notice.value = "";
  if (!window.confirm(portChangeConfirmText(port))) {
    return false;
  }
  saving.value = true;
  try {
    const updated = await setNetworkPort(port);
    network.value = updated;
    notice.value = `端口已保存为 ${updated.port}，请点「重启此工作目录业务服务」使其生效；生效后重新打印二维码海报。`;
    return true;
  } catch (err) {
    error.value = networkErrorMessage(err, "保存端口失败，请稍后重试");
    return false;
  } finally {
    saving.value = false;
  }
}

/**
 * 保存「使用 mDNS 主机名」开关；保存即生效（无需重启）。
 * 返回 true 表示保存成功；请求失败时返回 false。
 */
async function saveMdns(enabled: boolean): Promise<boolean> {
  if (network.value === null || mdnsSaving.value) {
    return false;
  }
  error.value = "";
  notice.value = "";
  mdnsSaving.value = true;
  try {
    const updated = await setNetworkMdns(enabled);
    network.value = updated;
    if (!enabled) {
      notice.value = "已关闭 mDNS 主机名：二维码地址恢复为 IP:端口。";
    } else if (updated.mdns_active) {
      notice.value = "已开启 mDNS 主机名：二维码地址为 http://zhan-tie-dan.local:<端口>/m，请重新打印二维码海报。";
    } else {
      // 广播未启动成功：mdnsFailure 计算属性会显示失败原因与回退 IP 提示。
      notice.value = "";
    }
    return true;
  } catch (err) {
    error.value = networkErrorMessage(err, "保存 mDNS 设置失败，请稍后重试");
    return false;
  } finally {
    mdnsSaving.value = false;
  }
}

export function useNetworkSettings() {
  return {
    network,
    loadError,
    saving,
    mdnsSaving,
    notice,
    error,
    envLocked,
    mdnsFailure,
    refresh,
    save,
    saveMdns,
  };
}
