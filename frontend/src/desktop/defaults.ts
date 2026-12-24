// 内置模板的默认标签：镜像 internal/template/template.go 的注册表。
//
// 标签覆盖接口只返回「应用覆盖后的标签」，不返回默认值，也不返回哪些字段
// 被覆盖过；前端需要默认值才能区分「未覆盖」与「已覆盖」、提供「恢复默认」，
// 并保证保存时不会把未改动的默认标签固化成覆盖。模板是内置的、与前端一起
// 打进同一个二进制，两处必须同步修改。

export const DEFAULT_LABELS: Record<string, Record<string, string>> = {
  "simple-a4-hw": {
    date: "日期",
    summary: "费用名称",
    amount: "金额",
    handler: "经办人",
    attachments: "附单据",
    witness: "证明人",
  },
  "simple-a4-rb": {
    date: "日期",
    summary: "费用名称",
    amount: "金额",
    handler: "报销人",
    attachments: "附单据",
  },
  "standard-a4-hw": {
    date: "日期",
    summary: "事由",
    amount: "合计金额",
    handler: "经办人",
    attachments: "单据及附件共",
    witness: "证明人",
  },
  "standard-a4-rb": {
    date: "日期",
    summary: "事由",
    amount: "合计金额",
    handler: "报销人",
    attachments: "单据及附件共",
  },
  "simple-a4-hw-payee": {
    date: "日期",
    summary: "费用名称",
    amount: "金额",
    handler: "经办人",
    attachments: "附单据",
    witness: "证明人",
    payee: "收款方",
  },
  "simple-a4-rb-payee": {
    date: "日期",
    summary: "费用名称",
    amount: "金额",
    handler: "报销人",
    attachments: "附单据",
    payee: "收款方",
  },
  "standard-a4-hw-payee": {
    date: "日期",
    summary: "事由",
    amount: "合计金额",
    handler: "经办人",
    attachments: "单据及附件共",
    witness: "证明人",
    payee: "收款方",
  },
  "standard-a4-rb-payee": {
    date: "日期",
    summary: "事由",
    amount: "合计金额",
    handler: "报销人",
    attachments: "单据及附件共",
    payee: "收款方",
  },
};

/** 模板字段的默认标签；模板或字段未登记时返回空串。 */
export function defaultLabel(templateId: string, key: string): string {
  return DEFAULT_LABELS[templateId]?.[key] ?? "";
}
