/**
 * Promise.withResolvers 运行时垫片（手写，不引入 core-js 等新依赖）。
 *
 * pdf.js 6.x（pdfjs-dist 6.5.438）在运行时多处调用 Promise.withResolvers()，
 * 该 API 属 ES2024，Safari 17.4 才提供；而本项目对外承诺 macOS 12+（Wails 的
 * 桌面窗口使用系统 WKWebView，WebKit 版本随 OS/Safari 更新，应用无法自带）。
 * 旧 WebKit（Safari < 17.4）上应用能启动，但 PDF 预览在构造 PDFWorker /
 * MessageHandler 时会因缺少该 API 抛错。
 *
 * 该模块必须作为各入口（桌面、手机、pdf.js worker）的第一个导入，保证
 * pdf.js 代码开始执行前垫片已安装；垫片幂等，重复导入无副作用。
 */

/** 与 TC39 提案一致的返回结构（本地声明，避免依赖 ES2024 lib）。 */
interface PromiseWithResolversResult<T> {
  promise: Promise<T>;
  resolve: (value: T | PromiseLike<T>) => void;
  reject: (reason?: unknown) => void;
}

type PromiseConstructorWithResolvers = PromiseConstructor & {
  withResolvers?: <T>() => PromiseWithResolversResult<T>;
};

const promiseConstructor = Promise as PromiseConstructorWithResolvers;

if (typeof promiseConstructor.withResolvers !== "function") {
  promiseConstructor.withResolvers = function <T>(): PromiseWithResolversResult<T> {
    let resolve!: (value: T | PromiseLike<T>) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
      resolve = res;
      reject = rej;
    });
    return { promise, resolve, reject };
  };
}

export {};
