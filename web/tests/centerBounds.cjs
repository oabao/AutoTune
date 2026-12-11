// 生产 CSS 下的中心读数几何验收：需要已启动的 rsi-web 与 Chrome for Testing。
// 用法：CHROME_PATH=/path/to/chrome BASE_URL=http://127.0.0.1:8088 npm run verify:center-bounds
let chromium;
try {
  ({ chromium } = require(process.env.PLAYWRIGHT_CORE || 'playwright-core'));
} catch {
  console.error('CENTER_BOUNDS_FAIL: 未找到 playwright-core，请用 PLAYWRIGHT_CORE 指向其目录');
  process.exit(2);
}

const CHROME = process.env.CHROME_PATH;
const BASE = process.env.BASE_URL || 'http://127.0.0.1:8088';
const USER = process.env.RSI_USER || 'admin';
const PASS = process.env.RSI_PASS || 'admin123';

if (!CHROME) {
  console.error('CENTER_BOUNDS_FAIL: 未设置 CHROME_PATH');
  process.exit(2);
}

const checks = [
  { label: '长读数', text: '1.0000000000000002', layers: 1 },
  { label: '极值读数', text: '-1.7976931348623157e+308', layers: 1 },
  { label: '原值读数', text: '1.0000000000000002', layers: 2 },
];

(async () => {
  const browser = await chromium.launch({ headless: false, executablePath: CHROME });
  const page = await browser.newPage({ viewport: { width: 1440, height: 1100 } });
  const errors = [];
  page.on('pageerror', (e) => errors.push(String(e)));

  await page.goto(BASE + '/', { waitUntil: 'networkidle' });
  await page.fill('input[placeholder="admin"]', USER);
  await page.fill('input[placeholder="请输入密码"]', PASS);
  await Promise.all([
    page.waitForURL((u) => !u.pathname.startsWith('/login'), { timeout: 15000 }).catch(() => {}),
    page.click('button[type="submit"]'),
  ]);
  await page.goto(BASE + '/components', { waitUntil: 'networkidle' });
  await page.waitForSelector('.fe0-preview-grid', { timeout: 15000 });

  const failures = [];
  const results = [];
  for (const check of checks) {
    const selector = `svg[aria-label="${check.label}"] text.fe0-center`;
    const layers = await page.$$eval(selector, (els) => els.map((el) => {
      const box = el.getBBox();
      return {
        text: el.textContent,
        x: box.x,
        width: box.width,
        right: box.x + box.width,
        font: getComputedStyle(el).fontSize,
      };
    }));
    results.push({ label: check.label, layers });
    if (layers.length !== check.layers) {
      failures.push(`${check.label}: 期望 ${check.layers} 层中心文字，实际 ${layers.length}`);
    }
    layers.forEach((layer, index) => {
      if (layer.text !== check.text) failures.push(`${check.label}[${index}]: 原文 ${JSON.stringify(layer.text)} ≠ ${JSON.stringify(check.text)}`);
      if (!(layer.width > 0)) failures.push(`${check.label}[${index}]: width=${layer.width}`);
      if (!(layer.x >= 0)) failures.push(`${check.label}[${index}]: x=${layer.x} < 0`);
      if (!(layer.right <= 160)) failures.push(`${check.label}[${index}]: right=${layer.right} > 160`);
    });
  }
  if (errors.length) failures.push(...errors.map((e) => `pageerror: ${e}`));

  await browser.close();
  if (failures.length) {
    console.error('CENTER_BOUNDS_FAIL', JSON.stringify({ failures, results }, null, 2));
    process.exit(1);
  }
  console.log('CENTER_BOUNDS_OK', JSON.stringify(results, null, 2));
})().catch((err) => {
  console.error('CENTER_BOUNDS_FAIL', err);
  process.exit(1);
});
