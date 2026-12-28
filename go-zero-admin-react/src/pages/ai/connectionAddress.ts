export function normalizeBase(value = '') {
  return value.trim().replace(/\/+$/, '');
}

// 这里只拦截可以直接识别的误填。域名解析和实际建连均由 ai-rpc 校验。
export function addressError(value: string, presets: string[]) {
  const base = normalizeBase(value);
  if (!base) return '请输入或选择 API 地址';
  if (presets.includes(base)) return;
  if (base.length > 512 || !/^https?:\/\/[^/]/i.test(base) || /[\s?#%\\@]/.test(base)
    || /\/\.{1,2}(?:\/|$)/.test(base) || !URL.canParse(base)) {
    return '请输入有效的 API 地址，不含账号、查询参数或片段';
  }
  const { protocol, hostname } = new URL(base);
  const internalIPv4 = /^[\d.]+$/.test(hostname) && /^(?:127|10|0|169\.254|192\.168|172\.(?:1[6-9]|2\d|3[01]))\./.test(hostname);
  if (protocol !== 'https:' || internalIPv4 || hostname === '[::1]' || (!hostname.includes('.') && !hostname.startsWith('['))
    || /\.(?:localhost|internal|local)\.?$/.test(hostname)) {
    return 'HTTP 和内网地址需先加入允许列表';
  }
}
