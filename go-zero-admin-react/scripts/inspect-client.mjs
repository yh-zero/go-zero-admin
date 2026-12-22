import { relative, resolve, sep } from 'node:path';
import { SyntaxKind as K } from 'typescript/unstable/ast';
import { API } from 'typescript/unstable/sync';

export function routeKey(method, path) {
  const canonical = path.replace(/\/$/, '').replace(/\/(?:\{[^/{}]+\}|:[\w]+)(?=\/|$)/g, '/{}');
  return method.toUpperCase() + ' ' + canonical;
}

function location(node) {
  const file = node.getSourceFile();
  const line = file.getLineAndCharacterOfPosition(node.getStart()).line + 1;
  return relative(process.cwd(), file.fileName).split(sep).join('/') + ':' + line;
}

// 只展开字面量、常量前缀和逐段拼接。插值保留原节点，用于检查路径及查询参数类型。
function parseUrl(node, checker) {
  const values = [];
  function expand(expr) {
    if (expr.kind === K.BinaryExpression && expr.operatorToken.kind === K.PlusToken) {
      return expand(expr.left) + expand(expr.right);
    }
    if (expr.kind === K.TemplateExpression) {
      return expr.head.text + expr.templateSpans.map(s => expand(s.expression) + s.literal.text).join('');
    }
    if (expr.kind === K.StringLiteral || expr.kind === K.NoSubstitutionTemplateLiteral) return expr.text;
    const type = checker.getTypeAtLocation(expr);
    if (type?.isStringLiteralType()) return type.value;
    values.push(expr);
    return '{' + (values.length - 1) + '}';
  }
  const url = expand(node);
  if (!url.startsWith('/') || url.includes('#')) return;
  const [pathname, query = ''] = url.split('?');
  const path = pathname.replace(/\/$/, '');
  if (path.split('/').some(s => s.includes('{') && !/^\{\d+\}$/.test(s))) return;
  const sample = url.replace(/\{\d+\}/g, '123');
  const pathArgs = [...path.matchAll(/\{(\d+)\}/g)].map(m => values[m[1]]);
  const queryArgs = new Map();
  for (const field of query.split('&').filter(Boolean)) {
    const m = /^([\w-]+)=\{(\d+)\}$/.exec(field);
    if (!m || queryArgs.has(m[1])) return;
    queryArgs.set(m[1], values[m[2]]);
  }
  return { path: path === '/ping' ? path : '/v1' + path, sample, pathArgs, queryArgs };
}

const helpers = new Map([
  ['apiGet', 'GET'], ['apiPost', 'POST'], ['apiPut', 'PUT'], ['apiDelete', 'DELETE'],
  ['apiGetDownload', 'GET'], ['apiPostDownload', 'POST'], ['apiPostForm', 'POST'],
]);

function inspectCalls(file, checker, result) {
  const aliases = new Map();
  const forms = new Map();
  const transport = file.fileName.endsWith('/utils/request.ts');
  function visit(node) {
    if (node.kind === K.ImportSpecifier) aliases.set(node.name.text, node.propertyName?.text ?? node.name.text);
    if (node.kind === K.CallExpression) {
      const name = node.expression.getText();
      const helper = aliases.get(name) ?? name;
      let method = helpers.get(helper);
      let [url, payload] = node.arguments;
      let protocol = helper.endsWith('Download') ? 'csv' : 'json';
      if (node.expression.name?.text === 'append' && url?.kind === K.StringLiteral) {
        const symbol = checker.getSymbolAtLocation(node.expression.expression);
        if (symbol) {
          if (!forms.has(symbol)) forms.set(symbol, new Map());
          forms.get(symbol).set(url.text, payload);
        }
      }
      if (transport) {
        // request.ts 中只核对专用会话调用，通用封装在调用处检查。
        if (name === 'request.post' && url.kind === K.Identifier && checker.getTypeAtLocation(url)?.isStringLiteralType()) {
          method = 'POST';
        }
      } else if (name === 'request.get' && url?.text === '/ping') {
        method = 'GET';
        payload = undefined;
      } else if (name === 'fetch' && file.fileName.endsWith('/api/aiStream.ts')) {
        const option = key => payload?.properties?.find(p => p.name?.text === key)?.initializer;
        method = option('method')?.text;
        const body = option('body');
        payload = body?.expression?.getText() === 'JSON.stringify' ? body.arguments[0] : undefined;
        url = url.right;
        protocol = 'sse';
        if (!method) result.pending.push(location(node) + ' 无法静态识别流式请求方法');
      } else if (!method && /^(?:api[A-Z]\w*|request\.\w+|fetch)$/.test(helper)) {
        result.pending.push(location(node) + ' 未识别的请求封装 ' + helper);
      }
      if (method) {
        const where = location(node);
        const parts = url && parseUrl(url, checker);
        if (!parts) result.pending.push(where + ' 无法静态展开 URL');
        else {
          const form = helper === 'apiPostForm' ? forms.get(checker.getSymbolAtLocation(payload)) : undefined;
          result.calls.push({
            ...parts, method, where, helper, protocol, form,
            key: routeKey(method, parts.path), payload, response: node.typeArguments?.[0],
          });
        }
      }
    }
    node.forEachChild(visit);
  }
  visit(file);
}

function inspectButtons(file, checker, result) {
  function visit(node) {
    let expr;
    if (node.kind === K.JsxAttribute && node.name.text === 'code' &&
        ['Auth', 'AiAccess'].includes(node.parent.parent.tagName.getText())) {
      expr = node.initializer?.expression ?? node.initializer;
    } else if (node.kind === K.CallExpression && node.expression.name?.text === 'includes' &&
        /(?:^|\.)(?:permCodes|permissions)$/.test(node.expression.expression.getText())) {
      expr = node.arguments[0];
      // 公共权限组件接收调用方传入的操作码。
      if (expr?.getText() === 'code' && /\/(?:Auth|AiShared)\.tsx$/.test(file.fileName)) expr = undefined;
    }
    if (expr) {
      const code = expr.kind === K.StringLiteral ? expr.text : checker.getTypeAtLocation(expr)?.value;
      if (typeof code !== 'string') result.pending.push(location(expr) + ' 动态权限码需人工核对');
      else result.buttons.push({ code, where: location(expr) });
    }
    node.forEachChild(visit);
  }
  visit(file);
}

// 沿用项目 tsconfig 和已锁定的 TypeScript 7。类型对象只能在该快照存活期间访问。
export function withClient(check, { buttons = false } = {}) {
  const api = new API();
  try {
    const config = resolve('tsconfig.app.json');
    const snapshot = api.updateSnapshot({ openProjects: [config] });
    const { program, checker, rootFiles } = snapshot.getProject(config);
    const result = { calls: [], buttons: [], pending: [], checker };
    for (const path of rootFiles) {
      const client = /\/src\/(?:api\/.*|utils\/request)\.ts$/.test(path);
      if (!client && !(buttons && /\/src\/.*\.tsx?$/.test(path))) continue;
      const file = program.getSourceFile(path);
      if (program.getSyntacticDiagnostics(path).length) throw new Error(relative('.', path) + ' 语法解析失败');
      if (client) inspectCalls(file, checker, result);
      else if (buttons) inspectButtons(file, checker, result);
    }
    if (!result.calls.length || (buttons && !result.buttons.length)) throw new Error('未找到前端请求或权限入口');
    return check(result);
  } finally {
    api.close();
  }
}

export function printReport({ summary, errors, pending }) {
  console.log(summary);
  for (const note of pending) console.warn('待核对 ' + note);
  for (const error of errors) console.error('不匹配 ' + error);
  if (errors.length) process.exitCode = 1;
}
