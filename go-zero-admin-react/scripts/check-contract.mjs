import { readFileSync } from 'node:fs';
import { isAbsolute, resolve } from 'node:path';
import { SymbolFlags, TypeFlags as F } from 'typescript/unstable/sync';
import { printReport, routeKey, withClient } from './inspect-client.mjs';

// goctl 1.10.2 的响应根节点没有 required。仅当处理器、返回类型及字段集合均可唯一核对时补足。
export function responseTags() {
  const dir = '../go-zero-admin/application/admin/api/desc/';
  const handlers = new Map();
  const types = new Map();
  function unique(map, key, value) {
    map.set(key, map.has(key) ? undefined : value);
  }
  const main = readFileSync(dir + 'admin.api', 'utf8');
  const files = Array.from(main.matchAll(/^import "([\w/-]+\.api)"/gm), m => readFileSync(dir + m[1], 'utf8'));
  for (const file of [main, ...files]) {
    const source = file.replace(/\/\/[^\n]*/g, '');
    for (const [, handler, verb, name] of source.matchAll(/@handler\s+(\w+)\s+(\w+)[^\r\n]+?returns\s*\((\w+)\)/g)) {
      unique(handlers, verb + ' ' + handler, name);
    }
    for (const [, name, body] of source.matchAll(/^\s*(?:type\s+)?(\w+)\s*\{([^{}]*)\}/gm)) {
      const tags = Array.from(body.matchAll(/json:"([^"]+)"/g), m => m[1].split(','));
      unique(types, name, tags);
    }
  }
  return (method, op, schema) => {
    const fields = types.get(handlers.get(method + ' ' + op.summary));
    const keys = Object.keys(schema.properties);
    if (fields?.length === keys.length && fields.every(([name]) => keys.includes(name))) {
      return fields.filter(([, ...tags]) => !tags.includes('optional') && !tags.includes('omitempty')).map(([name]) => name);
    }
  };
}

function contractRoutes(doc) {
  if (doc.swagger !== '2.0' || !doc.paths || !Object.keys(doc.paths).length) throw new Error('缺少 Swagger 2.0 客户端契约');
  const routes = new Map();
  for (const [path, methods] of Object.entries(doc.paths)) {
    for (const [method, op] of Object.entries(methods)) {
      const key = routeKey(method, path);
      if (routes.has(key)) throw new Error('重复路由 ' + key);
      const args = new Map();
      for (const p of op.parameters ?? []) {
        const name = p.in === 'body' ? 'body' : p.in + '.' + p.name;
        if (args.has(name)) throw new Error(key + ' 参数重复 ' + name);
        args.set(name, p);
      }
      routes.set(key, { path, method, op, args });
    }
  }
  return routes;
}

// 请求按客户端能发出的字段检查，响应按客户端实际声明依赖的字段检查。
// 允许后端增加响应字段、前端缩小请求枚举及局部更新显式传 null。
function typeChecker(checker, errors, pending) {
  const cached = new Map();
  function fields(type) {
    if (!cached.has(type.id)) {
      const props = checker.getPropertiesOfType(type);
      const types = checker.getTypeOfSymbol(props);
      cached.set(type.id, new Map(props.map((p, i) => [p.name, { type: types[i], optional: !!(p.flags & SymbolFlags.Optional) }])));
    }
    return cached.get(type.id);
  }

  function kindOf(type) {
    if (type.flags & F.StringLike) return 'string';
    if (type.flags & F.NumberLike) return 'number';
    if (type.flags & F.BooleanLike) return 'boolean';
    if (checker.isArrayType(type)) return 'array';
    if (type.getSymbol()?.name === 'File') return 'file';
    if (type.isObjectType() || type.isIntersectionType()) return 'object';
  }

  function compare(type, schema, label, response = false, required = true) {
    if (!type || type.flags & (F.Unknown | F.Any | F.Never) || !schema?.type) {
      pending.add(label + ' 缺少可判定的类型');
      return;
    }
    const variants = type.isUnionType() ? type.getTypes() : [type];
    let present = variants.filter(t => !(t.flags & (F.Undefined | F.Null)));
    if (!response && required && present.length !== variants.length) errors.add(label + ' 必填参数可能为空或省略');
    if (!present.length && response) errors.add(label + ' 前端只能接收空值');
    const expected = schema.type === 'integer' ? 'number' : schema.type;
    // 接收联合类型允许客户端处理额外的值，发送时每个分支都必须符合契约。
    if (response && present.length > 1) {
      const compatible = present.filter(t => kindOf(t) === expected);
      if (compatible.length > 1 && (expected === 'object' || expected === 'array')) {
        pending.add(label + ' 存在多个可接收的结构分支');
        return;
      }
      if (compatible.length) present = compatible;
    }
    for (const variant of present) {
      const kind = kindOf(variant);
      if (!kind) {
        pending.add(label + ' 需核对复杂类型');
        continue;
      }
      if (kind !== expected) {
        // 查询串由 axios 序列化，AI 筛选的服务端定义为字符串 true/false。
        if (kind === 'boolean' && expected === 'string' && label.endsWith('GET /v1/sys/ai/apps query.enabled')) continue;
        errors.add(label + ' 类型不符，前端 ' + kind + '，契约 ' + schema.type);
      } else if (kind === 'array') {
        compare(checker.getTypeArguments(variant)[0], schema.items, label + '[]', response);
      } else if (kind === 'object') {
        if (schema.additionalProperties) {
          const index = checker.getIndexInfosOfType(variant)[0];
          compare(index?.valueType, schema.additionalProperties, label + '[key]', response);
        } else {
          object(fields(variant), schema, label, response);
        }
      }
    }
  }

  function object(props, schema, label, response) {
    const required = new Set(schema.required);
    if (!response) {
      for (const name of required) {
        if (!props.has(name) || props.get(name).optional) errors.add(label + '.' + name + ' 缺少必填参数或声明为可选');
      }
    }
    for (const [name, field] of props) {
      const key = label + '.' + name;
      if (!Object.hasOwn(schema.properties ?? {}, name)) {
        if (!response || !field.optional) errors.add(key + ' 契约中没有该字段');
        continue;
      }
      if (response && !field.optional && !required.has(name)) {
        errors.add(key + ' 契约可省略，前端声明为必填');
      }
      compare(field.type, schema.properties[name], key, response, required.has(name) && !field.optional);
    }
  }
  return { compare, object };
}

export function checkContract(doc, client, tags = responseTags()) {
  const { checker, calls } = client;
  const routes = contractRoutes(doc);
  const covered = new Set();
  const errors = new Set();
  const pending = new Set(client.pending);
  const { compare, object } = typeChecker(checker, errors, pending);
  const typeOf = node => node && checker.getTypeAtLocation(node);
  const entries = fields => new Map(Array.from(fields, ([name, node]) => [name, { type: typeOf(node) }]));
  let responses = 0;
  let custom = 0;
  for (const call of calls) {
    const route = routes.get(call.key);
    const label = call.where + ' ' + call.method + ' ' + (route?.path ?? call.path);
    if (!route) {
      errors.add(label + ' 未注册该方法和路径');
      continue;
    }
    covered.add(call.key);
    const { path, method, op, args } = route;
    for (const p of args.values()) {
      if (p.in === 'header' && p.required) pending.add(label + ' 需核对传输层请求头 ' + p.name);
      if (!['query', 'formData', 'path', 'body', 'header'].includes(p.in)) pending.add(label + ' 未识别的参数位置 ' + p.in);
    }
    const pathNames = Array.from(path.matchAll(/\{([^}]+)\}/g), m => m[1]);
    if (pathNames.length !== call.pathArgs.length || pathNames.length !== [...args.values()].filter(p => p.in === 'path').length) {
      errors.add(label + ' 路径参数数目不匹配');
    }
    for (const [i, name] of pathNames.entries()) {
      const p = args.get('path.' + name);
      if (!p?.required) errors.add(label + ' 路径参数未声明必填 ' + name);
      else compare(typeOf(call.pathArgs[i]), p, label + ' path.' + name);
    }
    for (const location of ['query', 'formData']) {
      const params = [...args.values()].filter(p => p.in === location);
      const schema = {
        type: 'object', properties: Object.fromEntries(params.map(p => [p.name, p])),
        // goctl 把带 default 的表单参数也标为 required，服务端会填初值。
        required: params.filter(p => p.required && !Object.hasOwn(p, 'default')).map(p => p.name),
      };
      const key = label + ' ' + location;
      if (location === 'formData') {
        if (call.helper === 'apiPostForm' && !call.form) pending.add(key + ' 无法识别上传字段');
        else object(entries(call.form ?? []), schema, key, false);
      } else {
        const payload = method === 'get' && typeOf(call.payload);
        if (payload && !(payload.flags & F.Undefined)) {
          if (call.queryArgs.size) {
            pending.add(key + ' 查询串和参数对象混用，需核对重复键');
            const required = schema.required.filter(name => call.queryArgs.has(name));
            object(entries(call.queryArgs), { ...schema, required }, key, false);
            schema.required = schema.required.filter(name => !call.queryArgs.has(name));
          }
          compare(payload, schema, key, false, schema.required.length > 0);
        } else object(entries(call.queryArgs), schema, key, false);
      }
    }
    const body = args.get('body');
    const data = method !== 'get' && call.helper !== 'apiPostForm' && typeOf(call.payload);
    if (body && data) compare(data, body.schema, label + ' body', false, body.required);
    else if (body?.required) errors.add(label + ' 缺少请求体');
    else if (data && !(data.flags & F.Undefined)) errors.add(label + ' 契约不接受请求体');

    const schema = op.responses?.['200']?.schema;
    const protocol = op.produces?.includes('text/event-stream') ? 'sse' : op.produces?.includes('text/csv') ? 'csv' : 'json';
    if (protocol !== call.protocol || (call.helper === 'apiPostForm') !== !!op.consumes?.includes('multipart/form-data')) {
      errors.add(label + ' 传输协议不一致');
    }
    if (protocol !== 'json') {
      if (!op.produces?.includes('application/json') || schema?.type !== (protocol === 'csv' ? 'file' : 'string')) {
        errors.add(label + ' 特殊响应缺少成功类型或 JSON 错误出口');
      }
      custom++;
      continue;
    }
    const envelope = schema?.properties;
    if (envelope?.code?.type !== 'integer' || envelope?.msg?.type !== 'string') {
      errors.add(label + ' 缺少统一响应信封，请使用客户端契约');
      continue;
    }
    if (!call.response) {
      if (call.helper === 'apiGet') pending.add(label + ' 未声明结果类型');
      continue;
    }
    const result = envelope.result;
    if (!result) {
      errors.add(label + ' 缺少 result');
      continue;
    }
    let required = result.required;
    if (!required && result.properties) {
      required = tags(method, op, result);
      if (!required) {
        pending.add(label + ' 无法从 .api 核实结果根字段必填性');
        // 只跳过根字段的可选性判断。嵌套对象缺少 required 表示其字段均可省略。
        required = Object.keys(result.properties);
      }
    }
    compare(typeOf(call.response), { ...result, required }, label + ' result', true);
    responses++;
  }
  const unused = [...routes.keys()].filter(key => !covered.has(key));
  for (const key of unused) {
    if (!key.includes(' /v1/app/') && key !== 'GET /ready') pending.add(key + ' 未在后台客户端找到调用');
  }
  return {
    errors: [...errors], pending: [...pending],
    summary: '契约核对 ' + calls.length + ' 处请求，覆盖 ' + covered.size + '/' + routes.size +
      ' 个操作，' + responses + ' 个显式 JSON 结果类型，' + custom + ' 个流式或下载协议，' +
      unused.length + ' 个未调用操作，待核对 ' + pending.size + '，错误 ' + errors.size,
  };
}

if (import.meta.main ?? (process.argv[1] && import.meta.filename === resolve(process.argv[1]))) {
  const [file, ...extra] = process.argv.slice(2);
  if (!file || !isAbsolute(file) || extra.length) throw new Error('请传入 client.json 的绝对路径');
  const doc = JSON.parse(readFileSync(file, 'utf8'));
  printReport(withClient(client => checkContract(doc, client)));
}
