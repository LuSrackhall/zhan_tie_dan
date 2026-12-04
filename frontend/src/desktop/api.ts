// 桌面页与本机 HTTP 服务的接口封装。
// 所有请求都走同源相对路径：生产环境由 Wails 进程内资产通道路由到本机
// 服务，dev 模式由 Vite 代理 /api、/healthz 到 Go 服务。

/** 粘贴单 API 表示（与 internal/httpapi 的 slipJSON 对应）。 */
export interface Slip {
  id: string;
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

/** 新建粘贴单（桌面来源）。金额（分）与日期（YYYY-MM-DD）可选：
 * 金额省略时服务端落库为未填，日期省略时取服务器当天。 */
export function createSlip(input: {
  summary: string;
  handler: string;
  amount_cents?: number;
  slip_date?: string;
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
    }),
  });
}

/** 列出粘贴单；status 省略时返回全部（管理类接口，仅本机可用）。 */
export async function listSlips(status?: SlipStatus): Promise<Slip[]> {
  const query = status === undefined ? "" : `?status=${encodeURIComponent(status)}`;
  const body = await requestJSON<{ slips?: Slip[] }>(`/api/slips${query}`);
  return body.slips ?? [];
}

/** 作废粘贴单（管理类接口，仅本机可用）；重复作废返回 409 not_active。 */
export function voidSlip(slip: Slip): Promise<Slip> {
  return requestJSON(`/api/slips/${encodeURIComponent(slip.id)}/void`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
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

/** 打印样式：绿印 A4（默认）或白底黑框 A4。 */
export type PrintStyle = "green-a4" | "classic-a4";

/** 打印样式设置（与 internal/config 的 print.style 对应）。 */
export interface PrintStyleSettings {
  style: PrintStyle;
}

/** 读取当前打印样式（管理类接口，仅本机可用）。 */
export function getPrintStyle(): Promise<PrintStyleSettings> {
  return requestJSON("/api/settings/print-style");
}

/** 保存打印样式；保存后新的打印/预览请求立即按新样式渲染。 */
export function setPrintStyle(style: PrintStyle): Promise<PrintStyleSettings> {
  return requestJSON("/api/settings/print-style", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ style }),
  });
}
