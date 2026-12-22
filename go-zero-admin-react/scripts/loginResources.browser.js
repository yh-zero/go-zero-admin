// 用 Playwright CLI 在开发服务或生产预览中运行，所有业务请求仅使用内存样本。
// oxlint-disable-next-line no-unused-expressions -- 由 Playwright CLI 调用。
async page => {
  const origin = new URL(page.url()).origin;
  const context = await page.context().browser().newContext({ viewport: { width: 767, height: 900 } });
  const resources = [], unexpected = [];
  const check = (ok, message) => { if (!ok) throw new Error(message); };
  let failAnimation = false;
  try {
    context.on('weberror', event => unexpected.push(event.error().message));
    context.on('console', event => {
      if (event.type() === 'warning' && event.text().includes('[Rive:')) unexpected.push('Rive 运行时警告');
    });
    await context.route('**/*', route => {
      const url = new URL(route.request().url());
      const path = url.pathname;
      if (url.origin === origin && !path.startsWith('/v1/') && path !== '/ping') {
        // 开发服务另有一个 .wasm?url 脚本，只统计实际的二进制请求。
        const wasm = path.endsWith('.wasm') && route.request().resourceType() !== 'script';
        if (wasm || /RiveLoginCat|\/mascots\//.test(path)) resources.push(path);
        if (failAnimation && path.endsWith('.riv')) return route.abort();
        return route.continue();
      }
      if (url.origin === origin && path === '/v1/sys/auth/captcha') {
        return route.fulfill({ json: { code: 200, result: { enabled: false } } });
      }
      unexpected.push(path);
      return route.abort();
    });
    const tab = await context.newPage();
    await tab.goto(origin + '/login');
    const submit = tab.locator('.login-submit:enabled');
    await submit.waitFor();
    await tab.waitForLoadState('networkidle');
    check(resources.length === 0, '窄屏不应下载猫咪资源 ' + resources.join(', '));

    const ready = tab.locator('.login-mascot-canvas.is-ready canvas');
    const fallback = tab.locator('.login-mascot-fallback');
    await tab.setViewportSize({ width: 768, height: 900 });
    await ready.waitFor();
    check(await fallback.isHidden(), '动画就绪后应隐藏备用图');
    for (const suffix of ['login-cat.png', 'login-cat.riv', '.wasm']) {
      check(resources.filter(path => path.endsWith(suffix)).length === 1, '首次加载应仅请求一次 ' + suffix);
    }
    await tab.setViewportSize({ width: 767, height: 900 });
    await ready.waitFor({ state: 'detached' });
    failAnimation = true;
    const failed = tab.waitForEvent('requestfailed', request => request.url().endsWith('.riv'));
    await tab.setViewportSize({ width: 768, height: 900 });
    await failed;
    await tab.locator('.login-mascot-canvas').waitFor({ state: 'detached' });
    await fallback.evaluate(img => img.decode());
    check(await fallback.isVisible(), '动画失败后应显示备用图');
    check(await submit.isVisible(), '动画失败后应能继续登录');
    check(!unexpected.length, '页面异常或意外请求 ' + unexpected.join(', '));
    return 'PASS：窄屏无猫咪请求、宽屏按需加载、缩窄卸载、动画失败时保留备用图和登录表单';
  } finally { await context.close(); }
}
