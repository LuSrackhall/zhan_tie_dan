/**
 * 手机端 API 客户端：只调用面向局域网开放的接口
 * （新建粘贴单、读取粘贴单、下载 PDF），管理类接口不经手机端。
 */

/** 粘贴单的 API 表示，与 internal/httpapi 的 slipJSON 对应。 */
export interface SlipRecord {
  id: string;
  summary: string;
  handler: string;
  source: string;
  status: string;
  created_at: string;
  updated_at: string;
  voided_at: string | null;
  /** 金额（分）；未填（旧数据/旧客户端）时省略。 */
  amount_cents?: number;
  /** 服务端派生的金额大写；amount_cents 缺省时省略。 */
  amount_upper?: string;
  /** 日期 YYYY-MM-DD；未填时省略。 */
  slip_date?: string;
  /** 相对路径，如 /api/slips/PS-20261204-0001/pdf。 */
  pdf_url: string;
}

/** SlipApiError 携带后端机器可读错误码与 HTTP 状态，便于界面分流提示。 */
export class SlipApiError extends Error {
  readonly code: string;
  readonly status: number;

  constructor(code: string, message: string, status: number) {
    super(message);
    this.name = "SlipApiError";
    this.code = code;
    this.status = status;
  }
}

interface errorBody {
  error?: string;
  detail?: string;
}

/** 新建粘贴单（来源固定为 mobile），返回含 pdf_url 的记录。
 * 金额（分）与日期（YYYY-MM-DD）可选：金额省略时服务端落库为未填，
 * 日期省略时取服务器当天。 */
export async function createSlip(input: {
  summary: string;
  handler: string;
  amount_cents?: number;
  slip_date?: string;
}): Promise<SlipRecord> {
  let resp: Response;
  try {
    resp = await fetch("/api/slips", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ...input, source: "mobile" }),
    });
  } catch {
    throw new SlipApiError(
      "network",
      "网络连接失败，请确认手机与电脑在同一网络后重试",
      0,
    );
  }

  if (!resp.ok) {
    let body: errorBody = {};
    try {
      body = (await resp.json()) as errorBody;
    } catch {
      // 后端错误体固定为 JSON；解析失败时按状态码兜底。
    }
    throw new SlipApiError(
      body.error ?? "unknown",
      body.detail ?? `提交失败（HTTP ${resp.status}）`,
      resp.status,
    );
  }

  return (await resp.json()) as SlipRecord;
}

/** PDF 下载地址（服务端带 Content-Disposition: attachment）。 */
export function slipPdfDownloadUrl(slip: SlipRecord): string {
  return `${slip.pdf_url}?download=1`;
}
