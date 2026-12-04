/**
 * 旧 WebKit 运行时垫片（手写，不引入 core-js 等新依赖）。
 *
 * 背景：项目对外承诺 macOS 12+（Wails 桌面窗口使用系统 WKWebView，WebKit
 * 版本随 OS/Safari 更新，应用无法自带）。pdf.js 6.5.438 的现代构建在
 * worker 消息分发中无条件调用 Promise.try（ES2025，Safari 18.2+），仅靠
 * 手写垫片无法完整覆盖，因此主包与 worker 均改用 pdfjs-dist legacy 构建
 * （内嵌 core-js）；但 legacy 内嵌的 core-js 子集并不包含 pdf.js 实际用到
 * 的全部高版本 API（例如 worker 分发路径直接调用 Array.prototype.at），
 * 而 macOS 12 的初版 Safari 15.0/15.1 也缺失这些 API（15.4 才提供）。
 * 这里补齐语义简单、与 TC39 提案一致的几个，页面与 worker 共用：
 * Promise.withResolvers（Safari 17.4+）、Object.hasOwn / Array.prototype.at /
 * findLast / findLastIndex（Safari 15.4+）。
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

/** 按内建方法的属性形态（不可枚举）安装垫片；pdf.js 会校验 Array.prototype 的枚举属性。 */
function defineHelper(target: object, name: PropertyKey, value: unknown): void {
  Object.defineProperty(target, name, {
    value,
    writable: true,
    configurable: true,
    enumerable: false,
  });
}

if (typeof promiseConstructor.withResolvers !== "function") {
  defineHelper(promiseConstructor, "withResolvers", function <T>(): PromiseWithResolversResult<T> {
    let resolve!: (value: T | PromiseLike<T>) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
      resolve = res;
      reject = rej;
    });
    return { promise, resolve, reject };
  });
}

type ArrayPredicate = (value: unknown, index: number, array: unknown[]) => unknown;

/** ES2022/ES2023 原型方法在旧 WebKit 上可能缺失（本地声明，避免依赖新 lib）。 */
interface ArrayPrototypeHelpers {
  at?: (index: number) => unknown;
  findLast?: (predicate: ArrayPredicate, thisArg?: unknown) => unknown;
  findLastIndex?: (predicate: ArrayPredicate, thisArg?: unknown) => number;
}

const arrayPrototype = Array.prototype as unknown as ArrayPrototypeHelpers;

if (typeof arrayPrototype.at !== "function") {
  defineHelper(arrayPrototype, "at", function at(this: unknown[], index: number): unknown {
    const length = this.length;
    let position = Math.trunc(index) || 0;
    if (position < 0) {
      position += length;
    }
    if (position < 0 || position >= length) {
      return undefined;
    }
    return this[position];
  });
}

if (typeof arrayPrototype.findLast !== "function") {
  defineHelper(arrayPrototype, "findLast", function findLast(
    this: unknown[],
    predicate: ArrayPredicate,
    thisArg?: unknown,
  ): unknown {
    if (typeof predicate !== "function") {
      throw new TypeError("predicate must be a function");
    }
    for (let index = this.length - 1; index >= 0; index -= 1) {
      if (predicate.call(thisArg, this[index], index, this)) {
        return this[index];
      }
    }
    return undefined;
  });
}

if (typeof arrayPrototype.findLastIndex !== "function") {
  defineHelper(arrayPrototype, "findLastIndex", function findLastIndex(
    this: unknown[],
    predicate: ArrayPredicate,
    thisArg?: unknown,
  ): number {
    if (typeof predicate !== "function") {
      throw new TypeError("predicate must be a function");
    }
    for (let index = this.length - 1; index >= 0; index -= 1) {
      if (predicate.call(thisArg, this[index], index, this)) {
        return index;
      }
    }
    return -1;
  });
}

type ObjectConstructorWithHasOwn = ObjectConstructor & {
  hasOwn?: (target: object, property: PropertyKey) => boolean;
};

const objectConstructor = Object as ObjectConstructorWithHasOwn;

if (typeof objectConstructor.hasOwn !== "function") {
  Object.defineProperty(Object, "hasOwn", {
    configurable: true,
    writable: true,
    value: function hasOwn(target: object, property: PropertyKey): boolean {
      if (target === null || target === undefined) {
        throw new TypeError("Cannot convert undefined or null to object");
      }
      return Object.prototype.hasOwnProperty.call(Object(target), property);
    },
  });
}

export {};
