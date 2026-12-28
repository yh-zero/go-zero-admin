import test from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'vite';
import axios from 'axios';
import { requiredWritePermission } from '../src/utils/permissions.ts';
import { addressError, normalizeBase } from '../src/pages/ai/connectionAddress.ts';
import { configurableFields, exceedsInputLimit, fieldError, fieldValues, fixedInputError, inputBudgetError, messageInputs } from '../src/pages/ai/inputValues.ts';
const storage = () => { const values = new Map(); return { getItem: key => values.get(key) ?? null, setItem: (key, value) => values.set(key, value), removeItem: key => values.delete(key) }; };
const frame = (event, data) => `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`;

test('动态连接可手填公网 HTTPS，HTTP 与内网仅接受完整预设地址', () => {
  const preset = ['http://dify-internal/v1', 'https://127.0.0.1:9443/api/v1'];
  assert.equal(normalizeBase('  https://summary.example.test/v1/// '), 'https://summary.example.test/v1');
  assert.equal(addressError('https://summary.example.test/v1', []), undefined);
  assert.equal(addressError('https://10.example.test/v1', []), undefined);
  for (const address of preset) assert.equal(addressError(address + '/', preset), undefined);
  for (const address of ['', 'https://', 'http://dify-internal/v1/other', 'http://ai.example.test/v1',
    'https://localhost/v1', 'https://ai.internal/v1', 'https://127.0.0.1', 'https://[::1]', 'https://10.0.0.1', 'https://192.168.0.1',
    'https://user@ai.example.test/v1', 'https://ai.example.test/v1?query', 'https://ai.example.test/v1#fragment',
    'https://ai.example.test/a/../v1', 'ftp://ai.example.test/v1']) assert.ok(addressError(address, preset));
});

test('AI 写入按操作分别预检，带版本的删除请求仍校验权限', () => {
  for (const [method, path, permission] of [
    ['GET', '/connections', 'ai:app:list'], ['GET', '/resources', 'ai:app:list'],
    ['POST', '/connections', 'ai:app:save'], ['PUT', '/connections/9', 'ai:app:save'],
    ['DELETE', '/connections/9?version=7', 'ai:app:delete'],
    ['POST', '/apps', 'ai:app:save'], ['PUT', '/apps/9', 'ai:app:save'],
    ['DELETE', '/apps/9?version=7', 'ai:app:delete'], ['POST', '/apps/9/test', 'ai:app:test'],
    ['PUT', '/apps/9/roles', 'ai:app:grant'], ['POST', '/messages/stream', 'ai:chat:use'],
  ]) assert.equal(requiredWritePermission(method, '/sys/ai' + path), permission);
});

test('工作流的 query 由问题提供，常量、用户参数和旧版本互不覆盖', () => {
  const query = { name: 'query', label: '任务', type: 'text', required: true, max_length: 2 };
  const qty = { name: 'qty', type: 'number' };
  const lang = { name: 'lang', type: 'select', options: ['简体中文'] };
  const app = { name: '摘要', kind: 'workflow', synced: true, fields: [query, qty, lang] };
  assert.deepEqual(configurableFields('workflow', app.fields), [qty, lang]);
  assert.deepEqual(configurableFields('chat', app.fields), app.fields);
  assert.ok(fieldError(query, ' '));
  assert.ok(fieldError(query, '123'));
  assert.equal(fieldError(query, '12'), undefined);
  assert.equal(fieldError(query, '', true), undefined);
  assert.ok(fieldError(lang, '无效'));
  assert.ok(fieldError(qty, '1e999'));
  assert.ok(fieldError(qty, '0x10'));
  assert.equal(fieldError(qty, '0'), undefined);
  assert.deepEqual(fieldValues([qty, lang], ['0', '']), { qty: '0' });
  assert.deepEqual(messageInputs(app, '', ['测试', '0']), { question: '测试', inputs: { qty: '0' } });
  assert.deepEqual(messageInputs({ ...app, fields: [qty] }, '', ['2']), { question: '运行工作流 摘要', inputs: { qty: '2' } });
  assert.deepEqual(messageInputs({ ...app, fields: [], synced: false }, '问题', []), { question: '问题', inputs: undefined });
  assert.deepEqual(messageInputs({ ...app, kind: 'chat' }, '问题', ['文本']), { question: '问题', inputs: { query: '文本' } });
  assert.ok(exceedsInputLimit({ a: '字'.repeat(16000), b: '1' }));
  assert.equal(exceedsInputLimit({ a: '字'.repeat(16000) }), false);
});

test('固定值预留必填项的最短有效输入，工作流问题单独计数', () => {
  const fields = [
    { name: 'query', required: true, type: 'paragraph' },
    { name: 'team', required: true, type: 'select', max_length: 2, options: ['   ', '无效选项', '𠮷林'] },
    { name: 'qty', required: true, type: 'number' },
    { name: 'note', type: 'text' },
  ];
  const fixed = { note: '𠮷'.repeat(15997) };
  assert.equal(fixedInputError(fields, fixed, 'workflow'), undefined);
  assert.match(fixedInputError(fields, fixed, 'chat'), /至少预留 4 字/);
  assert.match(fixedInputError(fields, { ...fixed, note: fixed.note + '字' }, 'workflow'), /至少预留 3 字/);
  assert.match(fixedInputError([{ ...fields[1], name: 'query', required: false, options: [' ', '无效选项'] }], {}, 'workflow'), /没有有效选项/);
  assert.match(fixedInputError([{ ...fields[1], required: false, default: '𠮷林' }], { note: '字'.repeat(15999) }, 'chat'), /至少预留 2 字/);
  assert.equal(fixedInputError([{ ...fields[1], name: 'constructor' }], { constructor: '𠮷林' }, 'chat'), undefined);
});

test('参数额度兼容旧服务，保留零额度，用户清空可选默认值仍按服务端规则计数', () => {
  const app = { kind: 'workflow', fields: [{ name: 'query', default: '单独计数' }, { name: 'note', default: '简洁' }] };
  assert.equal(inputBudgetError(app, { note: '甲'.repeat(16000) }), undefined);
  assert.ok(inputBudgetError({ ...app, input_remaining: 0 }, { note: '𠮷' }));
  assert.ok(inputBudgetError({ ...app, input_remaining: 1 }));
  assert.equal(inputBudgetError({ ...app, input_remaining: 1 }, { note: '𠮷' }), undefined);
  assert.equal(inputBudgetError({ kind: 'workflow', fields: [app.fields[0]], input_remaining: 0 }), undefined);
});

test('工作流 query 保留已验证的选项原值，纯空白问题不会被当作有效输入', () => {
  const selected = ' 简体中文 ';
  const query = { name: 'query', type: 'select', options: [selected], required: true };
  const app = { kind: 'workflow', synced: true, fields: [query] };
  assert.equal(fieldError(query, selected), undefined);
  const result = messageInputs(app, '', [selected]);
  assert.deepEqual(result, { question: selected, inputs: undefined });
  assert.equal(fieldError(query, result.question), undefined);
  for (const type of ['text', 'paragraph', 'number']) {
    const field = { name: 'query', type, required: true };
    assert.ok(fieldError(field, '  \n '));
    assert.equal(messageInputs({ ...app, fields: [field] }, '', ['  \n ']).question, '');
  }
  assert.equal(messageInputs({ ...app, kind: 'chat' }, ' 普通提问 ', []).question, '普通提问');
});

test('AI流式发送复用鉴权、过期前刷新和取消，普通请求保持默认超时', async () => {
  const originalWindow = globalThis.window;
  const originalFetch = globalThis.fetch;
  const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
  globalThis.window = { localStorage: storage(), sessionStorage: storage(), addEventListener() {} };
  Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { locks: { request: async (_name, action) => action() } } });
  const server = await createServer({ configFile: false, envFile: false, logLevel: 'error', optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, watch: null, ws: false } });
  try {
    const { request, apiPost } = await server.ssrLoadModule('/src/utils/request.ts');
    const { ApiError, ApiConflictError } = await server.ssrLoadModule('/src/utils/response.ts');
    const { useAuthStore } = await server.ssrLoadModule('/src/stores/auth.ts');
    const { sendAiMessageStream, AiSendRejected } = await server.ssrLoadModule('/src/api/aiStream.ts');
    useAuthStore.getState().setSession({ access_token: 'test-access', refresh_token: 'test-refresh', expires_at: Date.now() / 1000 + 3600, refresh_expires_at: Date.now() / 1000 + 7200, session_id: 'test-session' });
    useAuthStore.getState().setPermCodes(['ai:chat:use']);
    let captured;
    let refreshes = 0;
    let connectionWrites = 0;
    request.defaults.adapter = async config => {
      captured = config;
      const result = config.url === '/sys/auth/refresh'
        ? { access_token: 'test-access-new', refresh_token: 'test-refresh-new', expires_at: Date.now() / 1000 + 3600, refresh_expires_at: Date.now() / 1000 + 7200, session_id: 'test-session' } : {};
      if (config.url === '/sys/auth/refresh') refreshes += 1;
      if (config.url === '/sys/ai/connections') {
        connectionWrites++;
        return { data: { code: 401 }, status: 200, statusText: 'OK', headers: {}, config };
      }
      if (config.url === '/sys/ai/connections/9') throw new axios.CanceledError('fixture', config);
      if (config.url === '/sys/ai/apps') return { data: { code: 409 }, status: 200, statusText: 'OK', headers: {}, config };
      return { data: { code: 200, result }, status: 200, statusText: 'OK', headers: {}, config };
    };
    const input = { request_id: '00000000-0000-4000-8000-000000000001', app_id: 3, question: 'local request' };
    const attempts = [];
    globalThis.fetch = async (url, options) => {
      attempts.push({ url, ...options });
      return new Response(frame('error', { message: '应用服务暂时不可用' }), { headers: { 'Content-Type': 'text/event-stream' } });
    };
    await assert.rejects(sendAiMessageStream(input, {}), { code: 500, message: '应用服务暂时不可用' });
    assert.equal(attempts.length, 1, '开流后错误不自动重放模型请求');
    assert.equal(refreshes, 0);
    assert.equal(attempts[0].headers.Authorization, 'Bearer test-access');
    assert.equal(attempts[0].headers.Accept, 'text/event-stream');
    assert.ok(attempts[0].signal instanceof AbortSignal);
    assert.deepEqual(JSON.parse(attempts[0].body), input);
    useAuthStore.setState({ expiresAt: Date.now() / 1000 - 1 });
    await assert.rejects(sendAiMessageStream(input, {}), { code: 500, message: '应用服务暂时不可用' });
    assert.equal(refreshes, 1, '过期会话开流前沿用统一刷新');
    assert.equal(attempts[1].headers.Authorization, 'Bearer test-access-new');
    assert.deepEqual(JSON.parse(attempts[1].body), input);
    const abort = new AbortController();
    abort.abort();
    await assert.rejects(sendAiMessageStream(input, {}, abort.signal), error => error.name === 'AbortError');
    const beforeDispatch = new AbortController();
    const preparing = sendAiMessageStream(input, { onDispatch: () => assert.fail('准备阶段取消不应发出请求') }, beforeDispatch.signal);
    beforeDispatch.abort();
    await assert.rejects(preparing, { name: 'AbortError' });
    assert.equal(attempts.length, 2, '取消后不发起请求');
    await apiPost('/sys/ordinary', { value: 1 });
    assert.equal(captured.timeout, 30_000);
    const { queryClient } = await server.ssrLoadModule('/src/utils/queryClient.ts');
    const { queryKeys } = await server.ssrLoadModule('/src/utils/queryKeys.ts');
    const testConnection = () => apiPost('/sys/ai/apps/15/test');
    useAuthStore.getState().setPermCodes(['ai:app:test']);
    await assert.rejects(testConnection(), { code: 403 });
    queryClient.setQueryData([queryKeys.profile], { is_super_admin: false });
    await assert.rejects(testConnection(), { code: 403 });
    queryClient.setQueryData([queryKeys.profile], { is_super_admin: true });
    useAuthStore.getState().setPermCodes(['ai:app:list']);
    await assert.rejects(testConnection(), { code: 403 });
    assert.equal(captured.url, '/sys/ordinary', '无权的请求不可发送到服务端');
    useAuthStore.getState().setPermCodes(['ai:app:test']);
    await testConnection();
    assert.equal(captured.url, '/sys/ai/apps/15/test');
    useAuthStore.getState().setPermCodes(['ai:app:save']);
    await assert.rejects(apiPost('/sys/ai/apps', {}), error =>
      error instanceof ApiError && error instanceof ApiConflictError && error.code === 409, '识别服务端明确拒绝的版本冲突');
    await assert.rejects(apiPost('/sys/ai/connections', {}), error =>
      error instanceof ApiError && !(error instanceof ApiConflictError) && error.code === 409, '会话刷新不代表服务端确认写入冲突');
    assert.equal(connectionWrites, 1, '认证刷新后不重放连接写入');
    assert.equal(refreshes, 2);
    await assert.rejects(request.put('/sys/ai/connections/9', { api_key: 'fixture' }), error =>
      axios.isCancel(error) && error.config === undefined && error.request === undefined, '取消异常不得携带密钥请求体');
    queryClient.clear();
    const message = { id: 81, request_id: input.request_id, thread_id: 9, question: input.question,
      answer: '回答', status: 'succeeded', tokens: null, created_at: 100, sources: [{ title: '资料', content: '摘录' }] };
    const meta = frame('meta', { request_id: input.request_id, thread_id: 9 });
    const delta = frame('delta', { text: '回答' });
    const done = frame('done', { message });
    const events = { headers: { 'Content-Type': 'text/event-stream' } };
    useAuthStore.getState().setDepartment(23);
    useAuthStore.getState().setPermCodes(['ai:chat:use']);
    let deltas = '';
    globalThis.fetch = async (_url, options) => {
      assert.equal(options.headers['X-Dept-Id'], '23');
      const bytes = new TextEncoder().encode(': ping\n\n' + (meta + delta + done).replaceAll('\n', '\r\n'));
      return new Response(new ReadableStream({ start(stream) {
        for (const byte of bytes) stream.enqueue(new Uint8Array([byte]));
      } }), events);
    };
    assert.deepEqual(await sendAiMessageStream(input, { onDelta: text => { deltas += text; } }), message);
    assert.equal(deltas, '回答');
    const corrected = { ...message, answer: '补全引用后的回答 [1]' };
    globalThis.fetch = async () => new Response(meta + delta + frame('done', { message: corrected }), events);
    assert.deepEqual(await sendAiMessageStream(input, {}), corrected, '以持久化后的终帧为准');
    for (const invalid of [meta + delta, delta + done, meta + meta + done,
      frame('meta', { request_id: 'other', thread_id: 9 }) + done,
      meta + frame('done', { message: { ...message, request_id: 'other' } }),
      meta + frame('done', { message: { ...message, thread_id: 7 } }),
      meta + frame('done', { message: { ...message, answer: '' } }),
      meta + frame('done', { message: { ...message, answer: ' \t\n　' } }),
      meta + frame('done', { message: { ...message, status: 'running' } }),
      meta + frame('done', { message: { ...message, status: 'failed' } }),
      meta + frame('done', { message: { ...message, tokens: -1 } }),
      meta + frame('done', { message: { ...message, sources: [{}] } }),
    ]) {
      globalThis.fetch = async () => new Response(invalid, events);
      await assert.rejects(sendAiMessageStream(input, {}), { code: 500 });
    }
    globalThis.fetch = async () => new Response(JSON.stringify({ code: 403, msg: '授权已撤回' }));
    await assert.rejects(sendAiMessageStream(input, {}), { code: 403, message: '授权已撤回' });
    for (const [status, code, msg, rejected] of [
      [200, 503, '暂时无法确认 AI 调用额度', true], [200, 503, ' ', false], [200, 429, '额度不足', true],
      [503, 503, '服务不可用', false], [503, 429, '服务不可用', false], [200, 500, '结果不确定', false],
    ]) {
      globalThis.fetch = async () => Response.json({ code, msg }, { status });
      await assert.rejects(sendAiMessageStream(input, {}), error =>
        error.code === code && (error instanceof AiSendRejected) === rejected);
    }
    globalThis.fetch = async () => new Response('Service Unavailable', { status: 503 });
    await assert.rejects(sendAiMessageStream(input, {}), error => error.code === 503 && !(error instanceof AiSendRejected));
    let cancelled = 0;
    globalThis.fetch = async () => new Response(new ReadableStream({
      start(stream) { stream.enqueue(new TextEncoder().encode(meta + delta + done)); },
      cancel() { cancelled++; },
    }), events);
    const next = new AbortController();
    await assert.rejects(sendAiMessageStream(input, { onDelta: () => next.abort() }, next.signal), { name: 'AbortError' });
    await assert.rejects(sendAiMessageStream(input, { onDelta: () => useAuthStore.getState().setDepartment(99) }), { name: 'AbortError' });
    assert.equal(cancelled, 2);
    await assert.rejects(sendAiMessageStream(input, {}), { code: 403 });
  } finally {
    await server.close();
    globalThis.window = originalWindow;
    globalThis.fetch = originalFetch;
    if (originalNavigator) Object.defineProperty(globalThis, 'navigator', originalNavigator);
    else delete globalThis.navigator;
  }
});
