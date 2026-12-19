import axios from 'axios';

const ANONYMOUS_AUTH_PREFIXES = ['/v1/auth/login', '/v1/auth/captcha', '/v1/auth/mfa/verify'];

function isAnonymousAuthRequest(config = {}) {
  const requestUrl = String(config.url || '');
  return ANONYMOUS_AUTH_PREFIXES.some((prefix) => requestUrl.startsWith(prefix));
}

export function getLoginPath() {
  const rawBase = (typeof window !== 'undefined' && window.__SUBLINK_CONFIG__?.basePath) || import.meta.env.VITE_APP_BASE_NAME || '';
  const normalized = String(rawBase).replace(/\/+$/, '');
  return `${normalized}/login`;
}

// 创建 axios 实例
const request = axios.create({
  baseURL: '/api',
  timeout: 30000, // 请求超时时间
  headers: {
    'Content-Type': 'application/json'
  }
});

// 请求拦截器 - 添加 token（匿名登录/验证码/MFA 验证接口不附带旧 token）
request.interceptors.request.use(
  (config) => {
    if (!isAnonymousAuthRequest(config)) {
      const token = localStorage.getItem('accessToken');
      if (token) {
        config.headers.Authorization = token;
      }
    }
    return config;
  },
  (error) => {
    return Promise.reject(error);
  }
);

async function tryParseJsonBlob(data, contentType) {
  if (!(data instanceof Blob)) {
    return null;
  }
  const type = String(data.type || contentType || '').toLowerCase();
  if (!type.includes('application/json') && !type.includes('text/json')) {
    return null;
  }
  try {
    const text = await data.text();
    return JSON.parse(text);
  } catch {
    return null;
  }
}

// 响应拦截器 - 处理错误
request.interceptors.response.use(
  async (response) => {
    const data = response.data;
    const parsedBlob = await tryParseJsonBlob(data, response.headers?.['content-type']);
    const payload = parsedBlob || data;

    // 检查业务逻辑错误码（后端返回 code 非 200 表示业务错误）
    if (payload && typeof payload.code === 'number' && payload.code !== 200) {
      // 构造业务错误对象并 reject，让调用方的 catch 能够捕获
      const error = new Error(payload.msg || '操作失败');
      error.response = parsedBlob ? { ...response, data: parsedBlob } : response;
      error.code = payload.code;
      error.data = payload;
      error.isBusinessError = true; // 标记为业务错误，便于区分
      return Promise.reject(error);
    }
    return data;
  },
  async (error) => {
    if (error.response) {
      const parsedBlob = await tryParseJsonBlob(error.response.data, error.response.headers?.['content-type']);
      if (parsedBlob) {
        error.response.data = parsedBlob;
        if (parsedBlob.msg) {
          error.message = parsedBlob.msg;
        }
      }

      const { status } = error.response;
      const requestConfig = error.config || {};

      // 401 未授权 - 清除 token 并跳转登录
      if (status === 401 && !isAnonymousAuthRequest(requestConfig)) {
        localStorage.removeItem('accessToken');
        const loginPath = getLoginPath();
        if (window.location.pathname !== loginPath) {
          window.location.href = loginPath;
        }
      }

      // 403 禁止访问
      if (status === 403) {
        console.error('没有权限访问该资源');
      }

      // 500 服务器错误
      if (status >= 500) {
        console.error('服务器错误');
      }
    }

    return Promise.reject(error);
  }
);

export default request;
