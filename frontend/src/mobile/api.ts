/**
 * 手机端 API 客户端：只调用面向局域网开放的接口
 * （读取当前模板、新建粘贴单、下载 PDF），管理类接口不经手机端。
 *
 * 扫码端不能选模板：建单请求永远不带 template_id，服务端对
 * source=mobile 强制使用桌面设定的当前模板。
 */

/** 字段的数据类型，与服务端 template.FieldKind 对应。 */
export type FieldKind = "date" | "text" | "summary" | "amount" | "count";

/** 一个字段定义；label 已应用该模板的标签覆盖。 */
export interface FieldDef {
  key: string;
  kind: FieldKind;
  label: string;
  required: boolean;
  core: boolean;
  /** count 类字段的单位（张 / 页），随模板而定。 */
  unit?: string;
}

/**
 * GET /api/template/current 的响应体。summary_min_runes / summary_max_runes
 * 是服务端 slip.SummaryMinRunes / slip.SummaryMaxRunes，name_max_runes 是
 * slip.NameMaxRunes：表单的计数、提示与提交校验只用这些值，前端不自带常量。
 */
export interface CurrentTemplate {
  template_id: string;
  template_name: string;
  /** 预印色（#RRGGBB，服务端已大写规范化）；手机端预印元素跟随它。 */
  color: string;
  /** 摘要去掉空白后的有效字符数下限。 */
  summary_min_runes: number;
  /** 摘要字符数上限（按码点计，空白也算字）。 */
  summary_max_runes: number;
  /** 姓名类字段（经办人、证明人等模板专有字段）的字符数上限（按码点计，空白也算字）。 */
  name_max_runes: number;
  fields: FieldDef[];
}

/** 粘贴单的 API 表示，与 internal/httpapi 的 slipJSON 对应。 */
export interface SlipRecord {
  id: string;
  template_id: string;
  template_name: string;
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
  /** 附件数；未填（旧数据）时为 null。 */
  attachments: number | null;
  /** 模板专有字段值（如 witness）。 */
  extra: Record<string, string>;
  /** 该单绑定模板的字段定义（标签已应用覆盖）。 */
  fields: FieldDef[];
  /** 相对路径，如 /api/slips/PS-20261204-0001/pdf。 */
  pdf_url: string;
}

/** 新建粘贴单的输入；模板由服务端按当前模板决定。 */
export interface CreateSlipInput {
  summary: string;
  handler: string;
  amount_cents: number;
  slip_date: string;
  attachments: number;
  extra: Record<string, string>;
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

/** 把非 2xx 响应转成 SlipApiError；错误体不是 JSON 时按状态码兜底。 */
async function toApiError(resp: Response, fallback: string): Promise<SlipApiError> {
  let body: errorBody = {};
  try {
    body = (await resp.json()) as errorBody;
  } catch {
    // 后端错误体固定为 JSON；解析失败时按状态码兜底。
  }
  return new SlipApiError(
    body.error ?? "unknown",
    body.detail ?? `${fallback}（HTTP ${resp.status}）`,
    resp.status,
  );
}

/**
 * 读取桌面设定的当前模板及其字段定义（含标签覆盖），手机端据此渲染表单。
 * 不缓存：桌面切换模板或改标签后，刷新手机页、「再填一张」或提交失败时
 * 重新读取都会跟随。
 */
export async function fetchCurrentTemplate(): Promise<CurrentTemplate> {
  let resp: Response;
  try {
    resp = await fetch("/api/template/current", {
      headers: { Accept: "application/json" },
      cache: "no-store",
    });
  } catch {
    throw new SlipApiError(
      "network",
      "网络连接失败，请确认手机与电脑在同一网络后重试",
      0,
    );
  }
  if (!resp.ok) {
    throw await toApiError(resp, "加载表单失败");
  }
  const body = (await resp.json()) as CurrentTemplate;
  if (
    !body ||
    !Array.isArray(body.fields) ||
    body.fields.length === 0 ||
    !Number.isInteger(body.summary_min_runes) ||
    !Number.isInteger(body.summary_max_runes) ||
    !Number.isInteger(body.name_max_runes)
  ) {
    throw new SlipApiError("invalid_response", "表单定义加载失败，请刷新重试", 0);
  }
  return body;
}

/** 新建粘贴单（来源固定为 mobile），返回含 pdf_url 的记录。 */
export async function createSlip(input: CreateSlipInput): Promise<SlipRecord> {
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
    throw await toApiError(resp, "提交失败");
  }

  return (await resp.json()) as SlipRecord;
}

/** PDF 下载地址（服务端带 Content-Disposition: attachment）。 */
export function slipPdfDownloadUrl(slip: SlipRecord): string {
  return `${slip.pdf_url}?download=1`;
}

/**
 * 建单失败且错误码属于这组时，原因多半是「桌面切了模板而手机页还是旧的」：
 * 服务端按新模板要求一个表单上没有的专有字段（field_required），或直接指出
 * 模板/字段对不上。手机页据此重载模板，而不是把用户无从修正的错误丢给用户。
 */
const TEMPLATE_CHANGED_CODES: ReadonlySet<string> = new Set([
  "field_required",
  "invalid_template",
  "unknown_field",
]);

/** 错误是否指向「当前模板已变更」。网络错误等一律为 false。 */
export function isTemplateChangedError(err: unknown): boolean {
  return err instanceof SlipApiError && TEMPLATE_CHANGED_CODES.has(err.code);
}

/**
 * 两份模板定义是否等价（同一模板、同一字段清单与标签、同一组长度限制）。
 * 用于判断重载到的模板是否真的变了：没变就不该重建表单、更不该说「模板已
 * 变更」。长度限制一并比较——模板没变但上限变了（服务端升级）时，表单的
 * 计数、提示与提交校验要按新值重建。
 */
export function sameTemplate(
  a: CurrentTemplate | null,
  b: CurrentTemplate | null,
): boolean {
  if (a === null || b === null) {
    return a === b;
  }
  if (
    a.template_id !== b.template_id ||
    a.fields.length !== b.fields.length ||
    a.summary_min_runes !== b.summary_min_runes ||
    a.summary_max_runes !== b.summary_max_runes ||
    a.name_max_runes !== b.name_max_runes
  ) {
    return false;
  }
  return a.fields.every((f, i) => {
    const other = b.fields[i];
    return (
      other !== undefined &&
      f.key === other.key &&
      f.kind === other.kind &&
      f.label === other.label &&
      f.required === other.required &&
      f.core === other.core &&
      (f.unit ?? "") === (other.unit ?? "")
    );
  });
}
