// 网络设置的共享状态：数据安全页与手机扫码海报页共用同一份端口数据与保存逻辑。
// 修改端口需要「重启此工作目录业务服务」生效；确认文案必须明确提示已打印的二维码海报会失效。

import { computed, ref } from "vue";
import {
  ApiError,
  getNetworkSettings,
  setNetworkCloudRedirect,
  setNetworkCloudRedirectBaseURL,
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
const cloudSaving = ref(false);
const notice = ref("");
const error = ref("");

const envLocked = computed(() => network.value?.port_source === "env");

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
 * 保存「使用云端跳转二维码」开关；保存即生效（无需重启）。
 * 返回 true 表示保存成功；请求失败时返回 false。
 */
async function saveCloudRedirect(enabled: boolean): Promise<boolean> {
  if (network.value === null || cloudSaving.value) {
    return false;
  }
  error.value = "";
  notice.value = "";
  cloudSaving.value = true;
  try {
    const updated = await setNetworkCloudRedirect(enabled);
    network.value = updated;
    notice.value = enabled
      ? `已开启云端跳转二维码：二维码地址为 ${updated.cloud_redirect_url ?? "云端固定链接"}，请重新打印二维码海报。`
      : "已关闭云端跳转二维码：二维码地址恢复为 IP:端口。";
    return true;
  } catch (err) {
    error.value = networkErrorMessage(err, "保存云端跳转设置失败，请稍后重试");
    return false;
  } finally {
    cloudSaving.value = false;
  }
}

/**
 * 保存「云端跳转服务地址」（用户自建 Cloudflare Worker 的域名）；保存即生效。
 * 返回 true 表示保存成功；请求失败时返回 false。
 */
async function saveCloudRedirectBaseURL(baseURL: string): Promise<boolean> {
  if (network.value === null || cloudSaving.value) {
    return false;
  }
  error.value = "";
  notice.value = "";
  cloudSaving.value = true;
  try {
    const updated = await setNetworkCloudRedirectBaseURL(baseURL.trim());
    network.value = updated;
    notice.value =
      updated.cloud_redirect_base_url === ""
        ? "已清空云端跳转服务地址。"
        : `已保存云端跳转服务地址：${updated.cloud_redirect_base_url}`;
    return true;
  } catch (err) {
    error.value = networkErrorMessage(err, "保存云端跳转服务地址失败，请稍后重试");
    return false;
  } finally {
    cloudSaving.value = false;
  }
}

export function useNetworkSettings() {
  return {
    network,
    loadError,
    saving,
    cloudSaving,
    notice,
    error,
    envLocked,
    refresh,
    save,
    saveCloudRedirect,
    saveCloudRedirectBaseURL,
  };
}
