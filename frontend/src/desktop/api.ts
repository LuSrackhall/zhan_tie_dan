// 桌面页与本机 HTTP 服务的接口封装。
// 所有请求都走同源相对路径：生产环境由本机 TCP 服务直接提供页面与接口，
// dev 模式由 Vite 代理 /api、/healthz 到 Go 服务。

/** 字段的数据类型（与 internal/template 的 FieldKind 对应）。 */
export type FieldKind = "date" | "text" | "summary" | "amount" | "count";

/** 模板的一个字段定义；label 已应用该模板的标签覆盖。 */
export interface FieldDef {
  key: string;
  kind: FieldKind;
  label: string;
  required: boolean;
  /** true = 公共字段（每张单都有）；false = 模板专有字段，值在 extra 里。 */
  core: boolean;
  /** count 类字段的单位（张 / 页），随模板而定。 */
  unit?: string;
}

/** 四边边距（mm）：表格外框（版心）距纸张四边的距离。 */
export interface Margins {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

/** 某版式的边距范围与版心最小尺寸（mm），由 GET /api/settings/template 下发。 */
export interface MarginLimit {
  min: Margins;
  max: Margins;
  min_form_width: number;
  min_form_height: number;
}

/** 一个内置模板：稳定 ID、显示名与字段清单，及当前生效/默认的四边边距。 */
export interface TemplateInfo {
  id: string;
  name: string;
  fields: FieldDef[];
  /** 当前生效的四边边距（mm）。 */
  margins: Margins;
  /** 该模板的默认边距（mm，= 现状几何）。 */
  default_margins: Margins;
}

/**
 * 模板设置：当前模板 + 全部内置模板 + 摘要长度上下限 + 姓名类字段长度上限
 * （GET/PUT /api/settings/template）。上下限由服务端 slip.SummaryMinRunes /
 * slip.SummaryMaxRunes 下发，姓名上限由 slip.NameMaxRunes 下发，表单校验与
 * 计数只认这些值，前端不自带常量。
 */
export interface TemplateSettings {
  template: string;
  templates: TemplateInfo[];
  /** 预印色（#RRGGBB，服务端已大写规范化）；只作用于预印层。 */
  color: string;
  /** 摘要去掉空白后的有效字符数下限。 */
  summary_min_runes: number;
  /** 摘要字符数上限（按码点计，空白也算字）。 */
  summary_max_runes: number;
  /** 姓名类字段（经办人、证明人等模板专有字段）的字符数上限（按码点计，空白也算字）。 */
  name_max_runes: number;
  /** 按版式（simple / standard）下发的边距范围与版心最小尺寸。 */
  margin_limits: Record<string, MarginLimit>;
}

/** 粘贴单 API 表示（与 internal/httpapi 的 slipJSON 对应）。 */
export interface Slip {
  id: string;
  /** 当前模板：建单时绑定；有效单可在字段 key 集合完全相同的模板间切换（只改版式）。 */
  template_id: string;
  template_name: string;
  summary: string;
  handler: string;
  source: "desktop" | "mobile";
  status: "active" | "voided";
  created_at: string;
  updated_at: string;
  voided_at: string | null;
  /** 金额（分）；未填（旧数据/旧客户端）时省略。 */
  amount_cents?: number;
  /** 服务端派生的金额大写；amount_cents 缺省时省略。 */
  amount_upper?: string;
  /** 日期 YYYY-MM-DD；未填时省略。 */
  slip_date?: string;
  /** 附件数；未填（旧数据）为 null。 */
  attachments: number | null;
  /** 模板专有字段值（如 witness）；旧数据为空对象。 */
  extra: Record<string, string>;
  /** 该单绑定模板的字段定义（标签已应用覆盖）。 */
  fields: FieldDef[];
  /** 有效单可切换的同字段模板（作废单为空数组）。 */
  switchable_templates: { id: string; name: string }[];
  pdf_url: string;
}

/** 粘贴单状态：有效 / 已作废。 */
export type SlipStatus = Slip["status"];

/** ApiError 把服务端统一错误体 {error, detail} 带上 HTTP 状态码。 */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

interface ErrorBody {
  error?: unknown;
  detail?: unknown;
}

async function throwApiError(res: Response): Promise<never> {
  let code = `http_${res.status}`;
  let message = `请求失败（HTTP ${res.status}）`;
  try {
    const body = (await res.json()) as ErrorBody;
    if (typeof body.error === "string" && body.error !== "") {
      code = body.error;
    }
    if (typeof body.detail === "string" && body.detail !== "") {
      message = body.detail;
    }
  } catch {
    // 非 JSON 响应（如静态入口的纯文本 503）：保留默认文案。
  }
  throw new ApiError(res.status, code, message);
}

async function requestJSON<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, { cache: "no-store", ...init });
  } catch {
    throw new ApiError(0, "network_error", "无法连接本机服务，请确认应用正在运行");
  }
  if (!res.ok) {
    await throwApiError(res);
  }
  return (await res.json()) as T;
}

/** 检查本机服务是否就绪。 */
export function checkHealth(): Promise<{ status: string }> {
  return requestJSON("/healthz");
}

/** 端口来源：配置文件或环境变量 ZTD_HTTP_PORT 覆盖。 */
export type PortSource = "config" | "env";

/** 端口冲突状态：空串 = 正常；port_in_use = 被其它程序占用；already_running = 已有本应用实例。 */
export type PortConflict = "" | "port_in_use" | "already_running";

/** 程序信息（GET /api/app/info，管理类接口，仅本机可用）。 */
export interface AppInfo {
  version: string;
  /** 配置端口（config.json 或 ZTD_HTTP_PORT）。 */
  configured_port: number;
  /** 当前实际监听端口；冲突时为本机回环临时端口。 */
  effective_port: number;
  port_source: PortSource;
  port_conflict: PortConflict;
  /** 局域网手机入口是否可用（冲突时为 false）。 */
  lan_available: boolean;
  /** 数据目录是否已绑定（data_dir_source != "default"）。 */
  data_dir_bound: boolean;
  /** 当前工作目录业务服务状态（GET /api/workdirs 同形）。 */
  service_state?: WorkdirServiceState;
}

/** 读取程序信息与端口状态（GET /api/app/info，管理类接口，仅本机可用）。 */
export function getAppInfo(): Promise<AppInfo> {
  return requestJSON("/api/app/info");
}

/** 工作目录业务服务状态：running / port_in_use / port_conflict_workdir / restart_required / error。 */
export type WorkdirServiceStatus = "running" | "port_in_use" | "port_conflict_workdir" | "restart_required" | "error" | string;

/** 一个工作目录业务服务的状态（GET /api/workdirs 的 workdirs 元素）。 */
export interface WorkdirServiceState {
  path: string;
  name: string;
  is_default: boolean;
  is_current: boolean;
  configured_port: number;
  effective_port: number;
  state: WorkdirServiceStatus;
  error_code: string;
  error_detail: string;
  conflict_with: string;
}

/** 工作目录业务服务状态表（GET /api/workdirs）。 */
export interface WorkdirsInfo {
  active: string;
  workdirs: WorkdirServiceState[];
  chooser_url?: string;
}

/** 读取全部工作目录业务服务状态（管理类接口，仅本机可用）。 */
export function getWorkdirs(): Promise<WorkdirsInfo> {
  return requestJSON("/api/workdirs");
}

/** 同窗口切换到另一个工作目录：返回 desktop_url，调用方 window.location.assign。 */
export function switchWorkdir(path: string): Promise<{ ok: boolean; desktop_url: string }> {
  return requestJSON("/api/workdirs/switch", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path }),
  });
}

/** 重启此工作目录业务服务（只停/起该目录服务，重读配置并试新端口）；成功后 desktop_url 为新端口页面。 */
export type WorkdirServiceRestart = WorkdirServiceState & { desktop_url: string };
export function restartWorkdirService(path: string): Promise<WorkdirServiceRestart> {
  return requestJSON("/api/workdirs/service/restart", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path }),
  });
}

/** 为 port_conflict_workdir 的工作目录一键自动分配可用端口并启动服务。 */
export function autoAssignWorkdirPort(path: string): Promise<WorkdirServiceRestart> {
  return requestJSON("/api/workdirs/auto-port", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path }),
  });
}

/** 网络设置（GET/PUT /api/settings/network）。 */
export interface NetworkSettings {
  /** 配置端口。 */
  port: number;
  /** 当前实际监听端口。 */
  effective_port: number;
  port_source: PortSource;
  /** 配置端口与生效端口不一致时为 true，需「重启此工作目录业务服务」生效。 */
  restart_required: boolean;
  /** 是否使用云端跳转二维码（每工作目录独立，默认 false）。 */
  cloud_redirect: boolean;
  /** 云端跳转 Worker 的基地址（用户自建 Worker 的域名，未配置为空串）。 */
  cloud_redirect_base_url: string;
  /** 开启时的固定跳转链接 https://<worker>/r/<token>（仅开启时返回）。 */
  cloud_redirect_url?: string;
  /** 最近一次云端上报的错误文本（空或缺失表示正常）。 */
  cloud_redirect_error?: string;
}

/** 读取端口设置（GET /api/settings/network，管理类接口，仅本机可用）。 */
export function getNetworkSettings(): Promise<NetworkSettings> {
  return requestJSON("/api/settings/network");
}

/** 保存端口（PUT /api/settings/network）；保存后由「重启此工作目录业务服务」生效。 */
export function setNetworkPort(port: number): Promise<NetworkSettings> {
  return requestJSON("/api/settings/network", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ port }),
  });
}

/** 保存「使用云端跳转二维码」开关（PUT /api/settings/network，保存即生效）。 */
export function setNetworkCloudRedirect(cloudRedirect: boolean): Promise<NetworkSettings> {
  return requestJSON("/api/settings/network", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ cloud_redirect: cloudRedirect }),
  });
}

/** 保存云端跳转服务地址（用户自建 Cloudflare Worker 的域名，PUT /api/settings/network）。 */
export function setNetworkCloudRedirectBaseURL(baseURL: string): Promise<NetworkSettings> {
  return requestJSON("/api/settings/network", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ cloud_redirect_base_url: baseURL }),
  });
}

/** 新建粘贴单（桌面来源）。模板省略时用服务端保存的当前模板。 */
export function createSlip(input: {
  summary: string;
  handler: string;
  amount_cents: number;
  slip_date: string;
  attachments: number;
  extra?: Record<string, string>;
}): Promise<Slip> {
  return requestJSON("/api/slips", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      summary: input.summary,
      handler: input.handler,
      source: "desktop",
      amount_cents: input.amount_cents,
      slip_date: input.slip_date,
      attachments: input.attachments,
      extra: input.extra ?? {},
    }),
  });
}

/** 列出粘贴单；status 省略时返回全部（管理类接口，仅本机可用）。 */
export async function listSlips(status?: SlipStatus): Promise<Slip[]> {
  const query = status === undefined ? "" : `?status=${encodeURIComponent(status)}`;
  const body = await requestJSON<{ slips?: Slip[] }>(`/api/slips${query}`);
  return body.slips ?? [];
}

/**
 * 订阅粘贴单变更事件（GET /api/slips/events，SSE）。
 * 事件只作为“该刷新列表了”的触发信号；返回的 EventSource 由调用方 close()。
 * 连接出错时依赖浏览器自动重连，不需要手动重建。
 */
export function subscribeSlipEvents(onChange: () => void): EventSource {
  const source = new EventSource("/api/slips/events");
  source.addEventListener("slips-changed", onChange);
  return source;
}

/** 作废粘贴单（管理类接口，仅本机可用）；重复作废返回 409 not_active。 */
export function voidSlip(slip: Slip): Promise<Slip> {
  return requestJSON(`/api/slips/${encodeURIComponent(slip.id)}/void`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
  });
}

/**
 * 把有效粘贴单切换到同字段集合的另一模板（只改版式，字段值原样保留）。
 * 作废单 409 not_active、字段集合不同 409 incompatible_template、未注册 400 invalid_template。
 */
export function switchSlipTemplate(slipId: string, templateId: string): Promise<Slip> {
  return requestJSON(`/api/slips/${encodeURIComponent(slipId)}/template`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ template_id: templateId }),
  });
}

/** 拉取粘贴单 PDF 的原始字节，供 PDF.js 渲染（预览与打印同一份数据）。 */
export async function fetchSlipPDF(slip: Slip): Promise<ArrayBuffer> {
  let res: Response;
  try {
    res = await fetch(slip.pdf_url, { cache: "no-store" });
  } catch {
    throw new ApiError(0, "network_error", "无法连接本机服务，请确认应用正在运行");
  }
  if (!res.ok) {
    await throwApiError(res);
  }
  return await res.arrayBuffer();
}

export interface PrintResult {
  opened: boolean;
  path?: string;
}

/** 请后端用系统默认 PDF 阅读器打开该粘贴单。 */
export function printSlip(slip: Slip): Promise<PrintResult> {
  return requestJSON(`/api/slips/${encodeURIComponent(slip.id)}/print`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
  });
}

export interface SaveResult {
  saved: boolean;
  path?: string;
}

/** 请后端弹出保存对话框另存该粘贴单；saved=false 表示用户取消。 */
export function saveSlip(slip: Slip): Promise<SaveResult> {
  return requestJSON(`/api/slips/${encodeURIComponent(slip.id)}/save`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
  });
}

/** 读取当前模板与全部内置模板及字段（管理类接口，仅本机可用）。 */
export function getTemplateSettings(): Promise<TemplateSettings> {
  return requestJSON("/api/settings/template");
}

/** 切换当前模板；只影响之后新建的粘贴单，已建的单子仍按各自模板渲染。 */
export function setTemplate(templateId: string): Promise<TemplateSettings> {
  return requestJSON("/api/settings/template", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ template: templateId }),
  });
}

/** 保存预印色（#RRGGBB）；返回与 GET /api/settings/template 相同的完整设置。 */
export function setPrintColor(color: string): Promise<TemplateSettings> {
  return requestJSON("/api/settings/print-color", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ color }),
  });
}

/** 整体替换某模板的标签覆盖表（空对象清除全部覆盖）；返回应用覆盖后的模板。 */
export function setTemplateLabels(
  templateId: string,
  labels: Record<string, string>,
): Promise<TemplateInfo> {
  return requestJSON("/api/settings/template-labels", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ template: templateId, labels }),
  });
}

/** 保存某模板的四边边距（mm）；等于默认值时清除覆盖。返回更新后的模板。 */
export function setTemplateMargins(templateId: string, margins: Margins): Promise<TemplateInfo> {
  return requestJSON("/api/settings/template-margins", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ template: templateId, margins }),
  });
}

/** 数据目录概况（GET /api/data/info）。 */
export interface DataInfo {
  /** 当前数据目录的绝对路径。 */
  data_dir: string;
  /** 数据目录来源：env（环境变量）、pointer（指针文件）或 default（平台默认）。 */
  data_dir_source: string;
  /** 数据目录是否已绑定：data_dir_source != "default"。 */
  data_dir_bound: boolean;
  db_bytes: number;
  config_bytes: number;
  fonts_bytes: number;
  total_bytes: number;
  /** 有效粘贴单数。 */
  slip_count: number;
  /** 已作废粘贴单数。 */
  voided_count: number;
  schema_version: number;
  /** 程序版本（构建时注入，开发构建为 dev）。 */
  app_version: string;
  /** 自动备份目录（<dataDir>/backups）。 */
  backup_dir: string;
  /** 上次自动备份时间（RFC3339）；没有时为空串。 */
  last_backup_at: string;
  /** 是否有待应用的导入暂存（重启后生效）。 */
  pending_import: boolean;
}

/** 读取数据目录占用与单据概况（管理类接口，仅本机可用）。 */
export function getDataInfo(): Promise<DataInfo> {
  return requestJSON("/api/data/info");
}

/** 已绑定数据目录项（GET /api/data/dirs 的 dirs 元素，含业务服务状态字段）。 */
export interface DataDirBinding {
  path: string;
  name: string;
  is_default: boolean;
  is_current: boolean;
  in_use: boolean;
  configured_port: number;
  effective_port: number;
  state: WorkdirServiceStatus;
  error_code: string;
  error_detail: string;
  conflict_with: string;
}

/** 数据目录注册表（GET /api/data/dirs）。 */
export interface DataDirsInfo {
  current: string;
  default: string;
  dirs: DataDirBinding[];
}

/** 读取数据目录注册表（管理类接口，仅本机可用）。 */
export function getDataDirs(): Promise<DataDirsInfo> {
  return requestJSON("/api/data/dirs");
}

/** 把一个数据目录加入注册表（先经 ValidateChangeDir 校验）。 */
export function addDataDir(path: string, name = ""): Promise<{ added: boolean; path: string }> {
  return requestJSON("/api/data/dirs", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, name }),
  });
}

/** 重命名一个已绑定工作目录。 */
export function renameDataDir(path: string, name: string): Promise<{ renamed: boolean }> {
  return requestJSON("/api/data/dirs/rename", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, name }),
  });
}

/** 把已绑定数据目录设为默认数据目录。 */
export function setDefaultDataDir(path: string): Promise<{ default: string }> {
  return requestJSON("/api/data/dirs/default", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path }),
  });
}

/** 移除一个数据目录绑定（只删绑定，不删数据文件）。 */
export function removeDataDir(path: string): Promise<{ removed: boolean }> {
  return requestJSON("/api/data/dirs/remove", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path }),
  });
}

/** 导出备份得到的 zip 内容与建议文件名。 */
export interface BackupFile {
  blob: Blob;
  filename: string;
}

/** 从 Content-Disposition 中取文件名；缺失时用默认名。 */
function backupFilename(disposition: string): string {
  const match = /filename\*?=(?:UTF-8'')?"?([^";]+)"?/i.exec(disposition);
  if (match && match[1] !== undefined) {
    const raw = match[1].trim();
    try {
      return decodeURIComponent(raw);
    } catch {
      return raw;
    }
  }
  return "zhan-tie-dan-backup.zip";
}

/** 下载 GET /api/data/export 的备份 zip（包含全部单据、设置与自定义字体）。 */
export async function exportBackup(): Promise<BackupFile> {
  let res: Response;
  try {
    res = await fetch("/api/data/export", { cache: "no-store" });
  } catch {
    throw new ApiError(0, "network_error", "无法连接本机服务，请确认应用正在运行");
  }
  if (!res.ok) {
    await throwApiError(res);
  }
  return {
    blob: await res.blob(),
    filename: backupFilename(res.headers.get("Content-Disposition") ?? ""),
  };
}

export interface SaveBackupResult {
  saved: boolean;
}

/** 把导出的备份交给桌面保存对话框；saved=false 表示用户取消。 */
export function saveBackupFile(filename: string, blob: Blob): Promise<SaveBackupResult> {
  return requestJSON(`/api/data/save-backup?filename=${encodeURIComponent(filename)}`, {
    method: "POST",
    headers: { "Content-Type": "application/zip" },
    body: blob,
  });
}

export interface PickResult {
  path: string;
  ok: boolean;
}

/** 弹出桌面目录选择对话框；ok=false 表示用户取消。 */
export function pickDirectory(title: string): Promise<PickResult> {
  return requestJSON("/api/data/pick-directory", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ title }),
  });
}

/** 弹出桌面备份文件选择对话框；ok=false 表示用户取消。 */
export function pickImportFile(): Promise<PickResult> {
  return requestJSON("/api/data/pick-import-file", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: "{}",
  });
}

export interface ImportResult {
  staged: boolean;
  restart_required: boolean;
}

/** 校验备份 zip 并写入导入暂存；重启应用后生效。 */
export function importBackup(path: string): Promise<ImportResult> {
  return requestJSON("/api/data/import", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path }),
  });
}

export interface ChangeDataDirResult {
  restart_required: boolean;
}

/** 切换数据目录（写指针文件）；重启应用后生效。 */
export function changeDataDir(path: string): Promise<ChangeDataDirResult> {
  return requestJSON("/api/data/change-dir", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path }),
  });
}

/**
 * 探测桌面原生动作是否可用。headless 服务对 save-backup 返回 503
 * desktop_unavailable；桌面模式会因空请求体返回 400 invalid_request。
 * 用空 body 探测不会弹出任何对话框或写文件。
 */
export async function probeDesktopActions(): Promise<boolean> {
  try {
    const res = await fetch("/api/data/save-backup", {
      method: "POST",
      headers: { "Content-Type": "application/zip" },
      body: new Blob([]),
      cache: "no-store",
    });
    if (res.ok) {
      return true;
    }
    if (res.status === 503) {
      return false;
    }
    try {
      const body = (await res.json()) as ErrorBody;
      return body.error !== "desktop_unavailable";
    } catch {
      return true;
    }
  } catch {
    return false;
  }
}
