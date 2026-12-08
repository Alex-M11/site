'use strict';
/* LaptopCheck Portable — інтерфейс. Працює лише з локальним сервером програми (127.0.0.1). */

const TOKEN = new URLSearchParams(location.search).get('t') || '';
const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => Array.from(el.querySelectorAll(s));
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

async function api(path, body) {
  const opt = { headers: { 'X-Token': TOKEN } };
  if (body !== undefined) {
    opt.method = 'POST';
    opt.headers['Content-Type'] = 'application/json';
    opt.body = JSON.stringify(body);
  }
  const r = await fetch(path, opt);
  if (!r.ok) throw new Error((await r.text()) || r.statusText);
  return r.json();
}

let S = null;          // стан з сервера
let view = 'start';    // поточний розділ
let mounted = null;
let offline = false;

const NAV = [
  { id: 'start', title: 'Старт', modules: [] },
  { id: 'auto', title: 'Автоперевірка', modules: ['auto'] },
  { id: 'system', title: 'Огляд системи', modules: ['system'] },
  { id: 'cpugpu', title: 'Процесор, пам\'ять, відео', modules: ['cpu', 'ram', 'gpu', 'stability'] },
  { id: 'storage', title: 'SSD / HDD', modules: ['storage'] },
  { id: 'battery', title: 'Акумулятор', modules: ['battery'] },
  { id: 'periph', title: 'Екран і периферія', modules: ['screen', 'periph'] },
  { id: 'security', title: 'Безпека й ідентифікація', modules: ['security', 'history'] },
  { id: 'windows', title: 'Windows і програми', modules: ['windows'] },
  { id: 'temps', title: 'Температури', modules: ['temps'] },
  { id: 'case', title: 'Огляд корпусу', modules: ['case'] },
  { id: 'report', title: 'Звіт', modules: [] },
];
const SEV_RANK = { ok: 0, info: 1, warn: 2, crit: 3 };
const SEV_ICON = { ok: '✓', info: 'i', warn: '!', crit: '!!' };
const SRC = { auto: 'авто', test: 'тест', manual: 'ручна оцінка' };

// ------------------------------------------------------------------ форматування
const gb = (b) => { const g = b / 2 ** 30; return (g >= 10 ? g.toFixed(0) : g.toFixed(1)) + ' ГБ'; };
const dgb = (b) => { const g = b / 1e9; return g >= 1000 ? (g / 1000).toFixed(1) + ' ТБ' : g.toFixed(0) + ' ГБ'; };
const tbw = (b) => (b >= 1e12 ? (b / 1e12).toFixed(1) + ' ТБ' : (b / 1e9).toFixed(0) + ' ГБ');
const n0 = (v) => (v === null || v === undefined || v === '' ? '—' : Math.round(Number(v)).toLocaleString('uk-UA'));
const has = (v) => v !== null && v !== undefined && v !== '';
const OUTPUTS = { 2147483648: 'вбудований', 11: 'eDP (вбудований)', 6: 'LVDS (вбудований)', 10: 'DisplayPort / USB-C', 5: 'HDMI', 4: 'DVI', 0: 'VGA', 15: 'Miracast', 16: 'опосередковане' };
const outName = (o) => (o === null || o === undefined ? '—' : OUTPUTS[o] || `тип ${o}`);
const data = (m) => S && S.session.data ? S.session.data[m] : null;
const test = (m) => S && S.session.tests ? S.session.tests[m] : null;
const busy = (m) => S && S.busy.includes(m);
const arr = (v) => (Array.isArray(v) ? v : v ? [v] : []);
const TEST_NAMES = { cpu: 'процесора', gpu: 'відеокарти', ram: 'оперативної пам\'яті', disk: 'поверхні диска', battery: 'розряду батареї' };
const testNames = (t) => String(t || '').split('+').map((x) => TEST_NAMES[x] || x).join(' + ');
const heavy = () => (S && S.running ? S.running.heavy : '');
const dur = (s) => { s = Math.round(s || 0); return s >= 3600 ? `${Math.floor(s / 3600)} год ${Math.floor(s % 3600 / 60)} хв` : s >= 60 ? `${Math.floor(s / 60)} хв ${s % 60} с` : `${s} с`; };
const kv = (rows) => `<table class="kv">${rows.filter((r) => has(r[1])).map(([k, v]) => `<tr><th>${esc(k)}</th><td>${v}</td></tr>`).join('')}</table>`;

function toast(msg, ms = 3500) {
  const t = document.createElement('div');
  t.className = 'toast';
  t.textContent = msg;
  document.body.appendChild(t);
  setTimeout(() => t.remove(), ms);
}

function confirmModal(title, html, ok = 'Продовжити', cancel = 'Скасувати') {
  return new Promise((resolve) => {
    const m = $('#modal');
    $('.box', m).innerHTML = `<h2>${esc(title)}</h2><div>${html}</div><div class="row">${cancel ? `<button class="btn" data-r="0">${esc(cancel)}</button>` : ''}<button class="btn primary" data-r="1">${esc(ok)}</button></div>`;
    m.classList.add('on');
    m.onclick = (e) => {
      const b = e.target.closest('[data-r]');
      if (!b) return;
      m.classList.remove('on');
      resolve(b.dataset.r === '1');
    };
  });
}

// ------------------------------------------------------------------ спільні блоки
function findingsHTML(modules, opts = {}) {
  const list = (S.findings || []).filter((f) => modules.includes(f.module) && (!opts.source || f.source === opts.source));
  if (!list.length) return opts.empty === false ? '' : `<p class="muted">${esc(opts.emptyText || 'Результатів поки немає.')}</p>`;
  return `<div class="findings">${list.map((f) => `
    <div class="finding ${f.sev}"><span class="ic">${SEV_ICON[f.sev]}</span>
      <div><div class="t">${esc(f.title)}</div>${f.detail ? `<div class="d">${esc(f.detail)}</div>` : ''}</div>
      <span class="src">${SRC[f.source] || ''}</span></div>`).join('')}</div>`;
}

function worst(modules) {
  let w = null;
  for (const m of modules) {
    const s = S.summary.modules[m];
    if (s && (w === null || SEV_RANK[s] > SEV_RANK[w])) w = s;
  }
  return w;
}

function manualHTML(keys) {
  return keys.map((k) => {
    const item = S.catalog.find((c) => c.key === k);
    if (!item) return '';
    return `<div class="manual" data-key="${k}">
      <div><b>${esc(item.title)}</b><div class="hint">${esc(item.hint)}</div></div>
      <div class="opts">
        <button data-mark="ok">Справно</button><button data-mark="minor">Незначна проблема</button>
        <button data-mark="major">Серйозна проблема</button><button data-mark="skip">Не перевірялось</button>
      </div>
      <input class="note" placeholder="Коментар (необов'язково): що саме помічено" maxlength="500">
    </div>`;
  }).join('');
}

function syncManual(root = document) {
  $$('.manual', root).forEach((el) => {
    const m = S.session.manual[el.dataset.key];
    $$('[data-mark]', el).forEach((b) => { b.className = m && m.status === b.dataset.mark ? 'sel-' + m.status : ''; });
    const inp = $('.note', el);
    if (document.activeElement !== inp && !inp.dataset.dirty) inp.value = m ? m.note || '' : '';
  });
}

async function setManual(key, status, note) {
  const cur = S.session.manual[key];
  if (status === undefined) status = cur ? cur.status : 'ok';
  await api('/api/manual', { key, status, note: note ?? (cur ? cur.note : '') });
  await refresh();
}

function placeholder(mod, what) {
  if (busy(mod)) return `<p class="row"><span class="spin"></span> Збираємо дані: ${esc(what)}…</p>`;
  const err = S.session.errors && S.session.errors[mod];
  return `${err ? `<div class="notice crit">Помилка збору даних: ${esc(err)}</div>` : ''}
    <p class="muted">Дані ще не зібрано.</p><button class="btn primary" data-act="collect" data-mod="${mod}">Зібрати дані: ${esc(what)}</button>`;
}

function refreshBtn(mod) {
  return busy(mod) ? '<span class="badge"><span class="spin"></span> оновлення…</span>' : `<button class="btn" data-act="collect" data-mod="${mod}">Оновити</button>`;
}

function adminNotice(what) {
  if (S.admin) return '';
  return `<div class="notice warn">Програма працює без прав адміністратора: ${esc(what)} можуть бути недоступні.
    <button class="btn" data-act="elevate" style="margin-left:8px">Перезапустити з правами адміністратора</button></div>`;
}

function set(id, html) {
  const el = document.getElementById(id);
  if (el && el.dataset.html !== html) { el.innerHTML = html; el.dataset.html = html; }
}

// ------------------------------------------------------------------ графіки
function drawChart(canvas, series, opts = {}) {
  const dpr = window.devicePixelRatio || 1;
  const w = canvas.clientWidth, h = canvas.clientHeight;
  if (!w || !h) return;
  canvas.width = w * dpr; canvas.height = h * dpr;
  const c = canvas.getContext('2d');
  c.scale(dpr, dpr);
  c.clearRect(0, 0, w, h);
  const pad = { l: 8, r: 8, t: 10, b: 10 };
  c.strokeStyle = '#e8ebef'; c.lineWidth = 1;
  for (let i = 0; i <= 4; i++) { const y = pad.t + (h - pad.t - pad.b) * i / 4; c.beginPath(); c.moveTo(pad.l, y); c.lineTo(w - pad.r, y); c.stroke(); }
  const len = opts.len || Math.max(2, ...series.map((s) => s.data.length));
  for (const s of series) {
    const d = s.data.filter((v) => v !== null && v !== undefined);
    if (d.length < 2) continue;
    const min = s.min ?? Math.min(...d), max = s.max ?? (Math.max(...d) * 1.1 || 1);
    c.strokeStyle = s.color; c.lineWidth = 2; c.beginPath();
    let started = false;
    s.data.forEach((v, i) => {
      if (v === null || v === undefined) return;
      const x = pad.l + (w - pad.l - pad.r) * (i + (len - s.data.length)) / (len - 1);
      const y = pad.t + (h - pad.t - pad.b) * (1 - (Math.min(Math.max(v, min), max) - min) / (max - min || 1));
      if (!started) { c.moveTo(x, y); started = true; } else c.lineTo(x, y);
    });
    c.stroke();
  }
}
const legend = (items) => `<div class="legend">${items.map(([c, t]) => `<span><i style="background:${c}"></i>${esc(t)}</span>`).join('')}</div>`;

// ------------------------------------------------------------------ датчики (спільне опитування)
const SENS = { samples: [], last: 0, timer: null, users: new Set() };
function sensorsUse(who, on) {
  if (on) SENS.users.add(who); else SENS.users.delete(who);
  if (SENS.users.size && !SENS.timer) { pollSensors(); SENS.timer = setInterval(pollSensors, 2000); }
  if (!SENS.users.size && SENS.timer) { clearInterval(SENS.timer); SENS.timer = null; }
}
async function pollSensors() {
  try {
    const r = await api('/api/sensors?since=' + SENS.last);
    for (const s of r.samples) { SENS.samples.push(s); SENS.last = Math.max(SENS.last, s.t); }
    if (SENS.samples.length > 900) SENS.samples.splice(0, SENS.samples.length - 900);
    document.dispatchEvent(new CustomEvent('sensors'));
  } catch (e) { /* сервер зайнятий */ }
}
const lastSample = () => SENS.samples[SENS.samples.length - 1];
const maxZone = (s) => { const z = arr(s && s.zones).map((x) => x.c).filter((c) => c > 0 && c < 150); return z.length ? Math.max(...z) : null; };

// ------------------------------------------------------------------ каркас: навігація та верхня панель
function renderChrome() {
  $('#demo').hidden = !S.demo;
  const items = NAV.map((n) => {
    const w = n.modules.length ? worst(n.modules) : null;
    return `<li><button data-nav="${n.id}" class="${view === n.id ? 'active' : ''}"><span class="dot ${w || ''}"></span>${esc(n.title)}</button></li>`;
  }).join('');
  if ($('#navlist').dataset.html !== items) { $('#navlist').innerHTML = items; $('#navlist').dataset.html = items; }
  set('navinfo', `${S.admin ? 'Права адміністратора: так' : 'Права адміністратора: ні'}<br>Звіти: ${esc(S.paths.reports)}`);
  const sum = S.summary;
  const busyTxt = S.busy.length ? `<span class="badge info"><span class="spin"></span> Збір даних: ${S.busy.length}</span>` : '';
  const R = S.running || {};
  let cpuTxt = heavy() ? `<span class="badge warn"><span class="spin"></span> Виконується тест ${esc(testNames(heavy()))}</span>` : '';
  if (R.battery && R.battery.running && R.battery.phase === 'waiting') cpuTxt = '<button class="badge warn" data-nav="battery" style="cursor:pointer">Тест батареї: від\'єднайте зарядний пристрій</button>';
  if (R.net && R.net.running) cpuTxt += '<span class="badge info"><span class="spin"></span> Тест інтернету</span>';
  if (AUTO.running) cpuTxt = `<button class="badge ${AUTO.need ? 'warn' : 'info'}" data-nav="auto" style="cursor:pointer"><span class="spin"></span> Автоперевірка: крок ${AUTO.cur + 1}/${AUTO.steps.length}${AUTO.need === 'unplug' ? ' — від\'єднайте зарядку!' : ''}</button>`;
  const risk = sum.risk === 'none' ? '' : `<button class="badge ${{ high: 'crit', medium: 'warn', low: 'ok' }[sum.risk]}" data-nav="report" style="cursor:pointer">${esc(sum.riskLabel)} · ${sum.crit} крит. · ${sum.warn} попер.</button>`;
  const title = NAV.find((n) => n.id === view).title;
  set('top', `<h2 style="margin:0">${esc(title)}</h2><span class="grow"></span>${busyTxt}${cpuTxt}${risk}
    <span class="badge">Виконано перевірок: ${sum.coveredPct}%</span>`);
}

async function refresh() {
  try {
    S = await api('/api/state');
    offline = false;
  } catch (e) {
    if (!offline) { offline = true; $('#view').innerHTML = '<div class="notice crit">Немає зв\'язку з програмою. Можливо, LaptopCheck було закрито. Запустіть LaptopCheck.exe знову.</div>'; mounted = null; }
    return;
  }
  renderChrome();
  const v = VIEWS[view];
  if (mounted !== view) {
    $('#view').innerHTML = v.shell();
    mounted = view;
    if (v.mount) v.mount();
  }
  if (v.update) v.update();
  syncManual($('#view'));
}

function go(id) {
  if (id === view) return;
  const old = VIEWS[view];
  if (old && old.unmount) old.unmount();
  view = id;
  mounted = null;
  $('#main').scrollTop = 0;
  refresh();
}

let pollTimer = null;
function loop() {
  clearTimeout(pollTimer);
  refresh().finally(() => { pollTimer = setTimeout(loop, S && (S.busy.length || heavy() || AUTO.running || (S.running && S.running.net.running)) ? 1000 : 2500); });
}

// ------------------------------------------------------------------ дії
const ACTIONS = {
  async collect(el) { await api('/api/collect', { modules: [el.dataset.mod] }); refresh(); },
  async elevate() {
    const ok = await confirmModal('Перезапуск з правами адміністратора', '<p>Windows покаже запит контролю облікових записів (UAC). Після підтвердження програма перезапуститься, зібрані дані збережуться.</p><p class="muted">Права адміністратора потрібні лише для читання SMART, TPM, BitLocker, сканування поверхні диска (лише читання) і перевірки цілісності Windows. Програма нічого не змінює в системі.</p>');
    if (!ok) return;
    const r = await api('/api/elevate', {});
    if (r.error) toast('Не вдалося перезапустити: ' + r.error);
    else toast('Перезапуск… Це вікно закриється.');
  },
};

document.addEventListener('click', async (e) => {
  const nav = e.target.closest('[data-nav]');
  if (nav) { go(nav.dataset.nav); return; }
  const mark = e.target.closest('[data-mark]');
  if (mark) {
    const box = mark.closest('.manual');
    const inp = $('.note', box);
    delete inp.dataset.dirty;
    await setManual(box.dataset.key, mark.dataset.mark, inp.value);
    return;
  }
  const act = e.target.closest('[data-act]');
  if (act && ACTIONS[act.dataset.act]) {
    e.preventDefault();
    try { await ACTIONS[act.dataset.act](act); } catch (err) { toast(err.message); }
  }
});
document.addEventListener('input', (e) => { if (e.target.matches('.manual .note')) e.target.dataset.dirty = '1'; });
document.addEventListener('change', async (e) => {
  if (e.target.matches('.manual .note')) {
    const box = e.target.closest('.manual');
    const cur = S.session.manual[box.dataset.key];
    delete e.target.dataset.dirty;
    await setManual(box.dataset.key, cur ? cur.status : 'skip', e.target.value);
  }
});

$('#btnQuit').addEventListener('click', async () => {
  if (!(await confirmModal('Завершити роботу?', '<p>Зібрані дані та звіти залишаться на флешці в папці LaptopCheck. Тимчасові файли буде видалено.</p><p class="muted">Якщо звіт ще не сформовано — спершу перейдіть у розділ «Звіт».</p>', 'Завершити'))) return;
  for (const v of Object.values(VIEWS)) if (v.unmount) v.unmount();
  await api('/api/quit', {}).catch(() => {});
  document.body.innerHTML = '<div style="padding:40px;font:16px Segoe UI,sans-serif">LaptopCheck завершив роботу. Це вікно можна закрити.</div>';
  setTimeout(() => window.close(), 800);
});

// ================================================================== РОЗДІЛИ
const VIEWS = {};

// ------------------------------------------------------------------ Старт
VIEWS.start = {
  shell: () => `
    <div id="st-notices"></div>
    <div class="card">
      <h2>Правила перевірки</h2>
      <div class="grid2">
        <div><h3>Що робить програма</h3><ul class="rules">
          <li>Зчитує характеристики, стан SSD/HDD, акумулятора, ідентифікаційні дані та журнал збоїв Windows.</li>
          <li>За вашою командою запускає контрольовані тести CPU, GPU, оперативної пам'яті й відеопам'яті — їх можна зупинити будь-коли.</li>
          <li>Сканує поверхню диска <b>лише на читання</b>, вимірює розряд батареї, перевіряє стан Windows (антивірус, майнери, засоби активації).</li>
          <li>Допомагає вручну перевірити екран, клавіатуру, тачпад, камеру, мікрофон, динаміки й порти.</li>
          <li>Зберігає звіт HTML/PDF на флешці в папці <b>LaptopCheck\\Reports</b>.</li></ul></div>
        <div><h3>Чого програма не робить</h3><ul class="rules">
          <li>Не змінює налаштування Windows, BIOS/UEFI і драйвери, нічого не встановлює.</li>
          <li>Не форматує й не записує нічого на диски ноутбука, не виконує руйнівних тестів.</li>
          <li>Не відкриває, не змінює і не видаляє особисті файли власника.</li>
          <li>Не підключається до Wi-Fi і не надсилає дані про ноутбук в інтернет. Інтернет використовується лише для необов'язкового тесту швидкості — тільки після натискання кнопки.</li></ul></div>
      </div>
      <div id="st-consent"></div>
    </div>
    <div class="card" id="st-auto-card"><h2>Перевірка однією кнопкою</h2>
      <p>Рекомендовано: програма сама по черзі виконає збір даних і всі автоматичні тести (пам'ять, диски, процесор, відеокарта, відеопам'ять, екран), а наприкінці сформує повний звіт. Вам залишиться лише ручна частина: огляд екрана, клавіатура, порти, корпус.</p>
      <div id="st-auto"></div></div>
    <h3 class="muted" style="margin:18px 0 6px">Або покроково вручну</h3>
    <div id="st-modes"></div>
    <div id="st-plan"></div>
    <div class="card tight row"><span class="muted grow" id="st-path"></span><button class="btn danger" id="btnReset">Почати нову перевірку</button></div>`,
  mount() {
    $('#btnReset').onclick = async () => {
      if (AUTO.running) { toast('Спершу зупиніть автоматичну перевірку.'); return; }
      if (!(await confirmModal('Почати нову перевірку?', '<p>Поточні результати буде збережено в архівний файл, а перевірка почнеться з нуля. Сформовані звіти залишаться.</p>', 'Почати заново'))) return;
      await api('/api/reset', {}).catch((e) => toast(e.message));
      AUTO.steps = []; AUTO.report = null;
      mounted = null; refresh();
    };
  },
  update() {
    const s = S.session;
    let notes = '';
    if (s.unfinished) notes += `<div class="notice crit"><b>Попередній навантажувальний тест не завершився.</b> Якщо ви не закривали програму вручну, ноутбук міг раптово вимкнутися або перезавантажитися під час тесту ${esc(testNames(s.unfinished.test))}. Це враховано у звіті.</div>`;
    if (S.paths.fallback) notes += `<div class="notice warn">Флешка недоступна для запису. Звіти тимчасово зберігаються в ${esc(S.paths.data)} — скопіюйте їх перед завершенням.</div>`;
    notes += adminNotice('SMART-дані накопичувачів, сканування дисків, стан TPM і BitLocker');
    set('st-notices', notes);
    set('st-auto', AUTO.running || AUTO.steps.length ? `<button class="btn primary big" data-nav="auto">${AUTO.running ? 'Автоматична перевірка триває — переглянути прогрес' : 'Переглянути результат автоматичної перевірки'}</button>` : autoOptionsHTML('st'));
    set('st-consent', s.consent
      ? '<div class="notice ok" style="margin:14px 0 0">Правила підтверджено. Можна переходити до перевірок.</div>'
      : `<label class="check"><input type="checkbox" id="c1"> <span>Власник ноутбука дозволив провести перевірку на цьому пристрої.</span></label>
         <label class="check"><input type="checkbox" id="c2"> <span>Я розумію, що навантажувальні тести нагрівають ноутбук, і що їх можна зупинити в будь-який момент.</span></label>
         <p class="muted small">Камера й мікрофон вмикаються лише в момент їх перевірки — браузер окремо запитає дозвіл.</p>`);
    const modeBtn = (m) => `<button class="btn ${m === 'full' ? 'primary' : ''} big" data-start="${m}">${m === 'full' ? 'Почати повну перевірку' : 'Почати швидку перевірку'}</button>`;
    set('st-modes', `<div class="modes">
      <div class="mode"><h2>Швидка перевірка</h2><p class="muted">Первинний огляд за 1–2 хвилини.</p>
        <ul><li>характеристики</li><li>SSD / HDD (SMART)</li><li>акумулятор</li><li>серійний номер і безпека</li><li>журнал збоїв Windows</li><li>стан Windows: антивірус, майнери, активатори</li></ul>${modeBtn('quick')}</div>
      <div class="mode"><h2>Повна перевірка</h2><p class="muted">Усі модулі; 40–90 хвилин разом із ручними тестами.</p>
        <ul><li>усе зі швидкої перевірки</li><li>тести CPU, GPU, оперативної пам'яті й відеопам'яті, температури</li><li>сканування поверхні диска, тест розряду батареї</li><li>екран (кольори, частота оновлення), клавіатура, тачпад, камера, звук</li><li>Wi-Fi, Ethernet, Bluetooth, USB, HDMI/USB-C, живлення</li><li>огляд корпусу</li></ul>${modeBtn('full')}</div></div>`);
    $$('[data-start]').forEach((b) => { b.onclick = () => startMode(b.dataset.start); });
    if (s.mode) {
      const cov = S.summary.coverage;
      const steps = [
        ['system', 'Огляд системи та порівняння з оголошенням', ['Збір характеристик']],
        ['storage', 'SSD / HDD', ['SSD / HDD (SMART)']],
        ['battery', 'Акумулятор', ['Акумулятор']],
        ['security', 'Безпека й ідентифікація', ['Безпека й ідентифікація']],
        ['windows', 'Windows і програми', ['Стан Windows і ПЗ']],
        ['cpugpu', 'Тести CPU, GPU, пам\'яті; журнал збоїв', ['Тест стабільності CPU', 'Тест GPU', 'Тест оперативної пам\'яті', 'Журнал збоїв Windows']],
        ['periph', 'Екран і периферія', ['Тест екрана (кольори)', 'Тест клавіатури', 'Тест тачпада']],
        ['case', 'Огляд корпусу', ['Загальний стан корпусу, тріщини']],
        ['report', 'Сформувати звіт', []],
      ];
      const done = (titles) => titles.length && titles.every((t) => (cov.find((c) => c.title === t) || {}).done);
      set('st-plan', `<div class="card"><h2>План ${s.mode === 'full' ? 'повної' : 'швидкої'} перевірки</h2>
        <div class="tile-list">${steps.filter((st) => s.mode === 'full' || ['system', 'storage', 'battery', 'security', 'windows', 'report'].includes(st[0])).map(([id, t, titles], i) =>
          `<div class="tile ${done(titles) ? 'new' : ''}"><b>${i + 1}.</b><span class="grow">${esc(t)}</span>${done(titles) ? '<span class="badge ok">виконано</span>' : ''}<button class="btn" data-nav="${id}">Перейти</button></div>`).join('')}</div></div>`);
    } else set('st-plan', '');
    set('st-path', `Звіти зберігаються в: ${esc(S.paths.reports)}`);
  },
};

async function startMode(mode) {
  if (!S.session.consent) {
    if (!$('#c1') || !$('#c1').checked || !$('#c2').checked) { toast('Підтвердьте обидва пункти правил перевірки.'); return; }
  }
  await api('/api/start', { mode, consent: true });
  toast(mode === 'full' ? 'Повну перевірку розпочато: збираємо дані…' : 'Швидку перевірку розпочато: збираємо дані…');
  await refresh();
  go('system');
}

// ------------------------------------------------------------------ Автоматична перевірка однією кнопкою
// Усі тести, що не потребують участі людини, виконуються по черзі; наприкінці формується звіт.
const AUTO = { running: false, stop: false, steps: [], cur: -1, started: 0, finished: 0, profile: 'standard', opts: {}, report: null, need: '', wake: null };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const T = (s) => (S && S.demo ? Math.max(10, Math.round(s / 10)) : s); // у демо-режимі тести вкорочено
const stampOf = (n) => { const t = test(n); return t ? JSON.stringify(t.started || t.time || '') : ''; };

async function waitFor(pred, timeoutS) {
  const t0 = Date.now();
  while (Date.now() - t0 < timeoutS * 1000) {
    if (AUTO.stop) return false;
    if (S && pred()) return true;
    await sleep(1000);
  }
  return false;
}
const waitRecord = (name, prev, timeoutS) => waitFor(() => stampOf(name) && stampOf(name) !== prev, timeoutS);

function beep(times = 2) {
  try {
    const ac = new AudioContext();
    for (let i = 0; i < times; i++) {
      const o = ac.createOscillator(), g = ac.createGain();
      o.frequency.value = 880; g.gain.value = 0.15; o.connect(g).connect(ac.destination);
      o.start(ac.currentTime + i * 0.5); o.stop(ac.currentTime + i * 0.5 + 0.3);
    }
    setTimeout(() => ac.close(), times * 600 + 200);
  } catch (e) { /* звук недоступний */ }
}

// Користувач зупинив браузерний тест (Esc): питаємо, чи продовжувати решту кроків.
async function askContinue(what) {
  if (AUTO.stop) return false;
  const go = await confirmModal('Тест зупинено', `<p>${esc(what)} зупинено вручну.</p><p>Продовжити автоматичну перевірку з наступного кроку?</p>`, 'Продовжити', 'Завершити перевірку');
  if (!go) AUTO.stop = true;
  return go;
}

const AUTO_PROFILES = {
  standard: { title: 'Стандартна', ram: 1, cpu: 300, gpu: 180, combined: 0, vram: 1024 },
  thorough: { title: 'Ретельна', ram: 2, cpu: 0, gpu: 0, combined: 1800, vram: 2048 },
};

function buildAutoPlan(profile, opts) {
  const P = AUTO_PROFILES[profile];
  const steps = [];
  const add = (id, title, est, run) => steps.push({ id, title, est, run, status: 'pending', note: '' });
  add('collect', 'Збір даних: система, SMART, батарея, безпека, журнал збоїв, Windows, периферія, мережа', 120, async () => {
    await api('/api/start', { mode: 'full', consent: true });
    await sleep(1500);
    if (!(await waitFor(() => !S.busy.length, 360))) return AUTO.stop ? 'stopped' : ['failed', 'збір даних триває надто довго'];
    const errs = Object.keys(S.session.errors || {});
    return errs.length ? ['done', 'з помилками в модулях: ' + errs.join(', ')] : 'done';
  });
  add('ram', `Тест оперативної пам'яті (${P.ram} ${P.ram > 1 ? 'проходи' : 'прохід'})`, 240 * P.ram, async () => {
    const prev = stampOf('ram');
    await api('/api/ram/start', { passes: P.ram, minutes: 30 * P.ram });
    if (!(await waitRecord('ram', prev, 30 * P.ram * 60 + 240))) return AUTO.stop ? 'stopped' : ['failed', 'тест не завершився вчасно'];
    const t = test('ram');
    return t.error ? ['failed', t.error] : ['done', `${gb(t.testedBytes)}, помилок: ${t.errors}`];
  });
  add('disk', 'Швидке сканування поверхні дисків (лише читання)', 150, async () => {
    const disks = arr((data('storage') || {}).disks).filter((d) => !d.isLaunchDisk && (d.busType || '').toUpperCase() !== 'USB');
    if (!disks.length) return ['skipped', 'внутрішні диски не знайдено'];
    if (!S.admin) return ['skipped', 'потрібні права адміністратора'];
    const notes = [];
    for (const d of disks) {
      const prev = stampOf('disk' + d.number);
      try { await api('/api/disk/start', { disk: d.number, mode: 'quick' }); } catch (e) { notes.push(`диск ${d.number}: ${e.message}`); continue; }
      if (!(await waitRecord('disk' + d.number, prev, 40 * 60))) return AUTO.stop ? 'stopped' : ['failed', `диск ${d.number}: сканування не завершилось`];
      const t = test('disk' + d.number);
      notes.push(`диск ${d.number}: помилок ${t.errors}, повільних блоків ${t.slow + t.verySlow}`);
    }
    return ['done', notes.join('; ')];
  });
  if (P.combined) {
    add('combined', `Комбінований тест CPU + GPU (${dur(T(P.combined))})`, T(P.combined) + 30, async () => {
      const prev = stampOf('cpu');
      await api('/api/cpu/start', { seconds: T(P.combined), combined: true });
      const g = await runGpuTest(T(P.combined), { combined: true });
      if (g && !g.completed && !g.contextLost && !g.unsupported) { await askContinue('Комбінований тест'); return 'stopped'; }
      await waitRecord('cpu', prev, 300);
      const t = test('cpu') || {};
      return ['done', `помилок CPU: ${t.errors ?? '—'}, середня частота кадрів ${g && g.avgFps ? g.avgFps : '—'}`];
    });
  } else {
    add('cpu', `Тест стабільності процесора (${dur(T(P.cpu))})`, T(P.cpu) + 15, async () => {
      const prev = stampOf('cpu');
      await api('/api/cpu/start', { seconds: T(P.cpu) });
      if (!(await waitRecord('cpu', prev, T(P.cpu) + 300))) { if (AUTO.stop) await api('/api/cpu/stop', {}).catch(() => {}); return AUTO.stop ? 'stopped' : ['failed', 'тест не завершився вчасно']; }
      const t = test('cpu');
      return ['done', `помилок: ${t.errors}${has(t.dropPct) ? `, зниження швидкості ${Math.max(0, t.dropPct)}%` : ''}`];
    });
    add('gpu', `Тест відеокарти (${dur(T(P.gpu))})`, T(P.gpu) + 5, async () => {
      const g = await runGpuTest(T(P.gpu));
      if (!g) return ['failed', 'тест не запустився'];
      if (g.unsupported) return ['skipped', g.error || 'WebGL2 недоступний'];
      if (!g.completed && !g.contextLost) { await askContinue('Тест відеокарти'); return 'stopped'; }
      return ['done', `${g.avgFps || '—'} кадр/с, розбіжностей: ${g.mismatches}${g.contextLost ? ', скидання драйвера!' : ''}`];
    });
  }
  add('vram', `Тест відеопам'яті (до ${P.vram / 1024} ГБ)`, P.vram / 12, async () => {
    const r = await runVramTest(P.vram);
    if (!r) return ['failed', 'тест не запустився'];
    if (r.unsupported) return ['skipped', r.error || 'недоступний'];
    if (!r.completed && !r.contextLost) { await askContinue('Тест відеопам\'яті'); return 'stopped'; }
    return ['done', `${r.mb} МБ, розбіжностей: ${r.mismatches}`];
  });
  add('refresh', 'Вимірювання частоти оновлення екрана', 10, async () => {
    const r = await runRefreshTest();
    return r ? ['done', `${r.measuredHz} Гц${r.declaredHz ? ` (заявлено ${r.declaredHz} Гц)` : ''}`] : ['skipped', 'вимірювання перервано'];
  });
  if (opts.battery) {
    add('battery', 'Тест розряду батареї (10 хв, потрібно від\'єднати зарядку)', 660, async () => {
      const prev = stampOf('battery');
      await api('/api/battery/start', { minutes: 10 });
      AUTO.need = 'unplug'; beep(3); refresh();
      let skipped = false;
      const ok = await waitFor(() => {
        const b = S.running.battery;
        if (b.running && b.phase === 'running') AUTO.need = '';
        if (b.running && b.phase === 'waiting' && b.waiting > 180 && !skipped) { skipped = true; api('/api/battery/stop', {}).catch(() => {}); }
        return stampOf('battery') && stampOf('battery') !== prev;
      }, 25 * 60);
      AUTO.need = '';
      if (!ok) { if (AUTO.stop) await api('/api/battery/stop', {}).catch(() => {}); return AUTO.stop ? 'stopped' : ['failed', 'тест не завершився вчасно']; }
      const t = test('battery');
      if (t.notUnplugged) return ['skipped', 'зарядний пристрій не від\'єднали протягом 3 хв'];
      AUTO.need = 'replug'; beep(2);
      setTimeout(() => { if (AUTO.need === 'replug') AUTO.need = ''; }, 60000);
      return ['done', `${t.avgW} Вт${has(t.estRuntimeMin) ? `, автономність ≈ ${dur(t.estRuntimeMin * 60)}` : ''}`];
    });
  }
  if (opts.net) {
    add('net', 'Тест швидкості інтернету', 30, async () => {
      const prev = stampOf('net');
      await api('/api/net/start', {});
      if (!(await waitRecord('net', prev, 150))) return AUTO.stop ? 'stopped' : ['failed', 'немає відповіді'];
      const t = test('net');
      return t.ok ? ['done', `↓ ${t.downMbps} / ↑ ${t.upMbps} Мбіт/с`] : ['failed', t.error || 'помилка'];
    });
  }
  add('report', 'Формування повного звіту (HTML + PDF)', 45, async () => {
    await saveAutoSummary();
    const r = await api('/api/report', {});
    if (r.error) return ['failed', r.error];
    AUTO.report = r;
    return ['done', r.pdf ? 'HTML і PDF збережено' : 'HTML збережено; PDF: ' + (r.pdfNote || 'не створено')];
  });
  return steps;
}

async function saveAutoSummary() {
  const result = {
    profile: AUTO.profile, profileTitle: AUTO_PROFILES[AUTO.profile].title, stopped: AUTO.stop,
    seconds: Math.round((Date.now() - AUTO.started) / 1000),
    steps: AUTO.steps.filter((s) => s.id !== 'report').map((s) => ({ id: s.id, title: s.title, status: s.status, note: s.note })),
  };
  await api('/api/test', { name: 'auto', result }).catch(() => {});
}

async function startAuto(profile, opts) {
  if (AUTO.running) { go('auto'); return; }
  if (!S.session.consent && (!$('#c1') || !$('#c1').checked || !$('#c2').checked)) { toast('Спершу підтвердьте обидва пункти правил перевірки на сторінці «Старт».'); go('start'); return; }
  if (heavy()) { toast('Дочекайтеся завершення тесту, що зараз виконується.'); return; }
  const P = AUTO_PROFILES[profile];
  const steps = buildAutoPlan(profile, opts);
  const total = steps.reduce((a, s) => a + s.est, 0);
  const ok = await confirmModal(`Запустити автоматичну перевірку (${P.title.toLowerCase()})?`, `<p>Програма по черзі виконає <b>${steps.length} кроків</b> і сформує звіт. Орієнтовна тривалість: <b>≈${Math.max(1, Math.round(total / 60))} хв</b>.</p>
    <ul class="rules small"><li>Підключіть зарядний пристрій${opts.battery ? ' (під час тесту батареї програма попросить його від\'єднати)' : ''} і не накривайте вентиляційні отвори.</li>
    <li>Закрийте інші програми: тест пам'яті займе більшу частину вільної пам'яті.</li>
    <li>Ноутбук нагріватиметься, вентилятори шумітимуть — це нормально. Прислухайтеся, чи немає скреготу.</li>
    <li>Під час тестів відеокарти й екрана вікно заповнить анімація. <b>Esc</b> зупиняє поточний тест.</li>
    ${S.admin ? '' : '<li><b>Без прав адміністратора</b> сканування дисків і перевірку цілісності Windows буде пропущено.</li>'}</ul>`, 'Запустити');
  if (!ok) return;
  Object.assign(AUTO, { running: true, stop: false, steps, cur: -1, started: Date.now(), finished: 0, profile, opts, report: null, need: '' });
  try { AUTO.wake = navigator.wakeLock ? await navigator.wakeLock.request('screen') : null; } catch (e) { AUTO.wake = null; } // екран не згасне під час тестів
  go('auto');
  loop();
  for (let i = 0; i < steps.length; i++) {
    const st = steps[i];
    if (AUTO.stop) { st.status = 'stopped'; continue; }
    AUTO.cur = i; st.status = 'running'; st.t0 = Date.now(); refresh();
    try {
      const r = await st.run();
      const [status, note] = Array.isArray(r) ? r : [r, ''];
      st.status = AUTO.stop && status !== 'done' ? 'stopped' : status; st.note = note || '';
    } catch (e) { st.status = 'failed'; st.note = e.message; }
    st.secs = Math.round((Date.now() - st.t0) / 1000);
    refresh();
  }
  if (AUTO.stop) await saveAutoSummary();
  AUTO.running = false; AUTO.finished = Date.now(); AUTO.cur = -1; AUTO.need = '';
  if (AUTO.wake) { AUTO.wake.release().catch(() => {}); AUTO.wake = null; }
  beep(1);
  toast(AUTO.stop ? 'Автоматичну перевірку зупинено.' : 'Автоматичну перевірку завершено. Звіт сформовано.', 6000);
  if (view !== 'auto') go('auto'); else refresh();
}

async function stopAuto() {
  if (!(await confirmModal('Зупинити автоматичну перевірку?', '<p>Поточний тест буде зупинено, решту кроків пропущено. Уже отримані результати збережуться.</p>', 'Зупинити', 'Продовжити'))) return;
  AUTO.stop = true;
  for (const p of ['/api/cpu/stop', '/api/ram/stop', '/api/disk/stop', '/api/battery/stop']) api(p, {}).catch(() => {});
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
}

function autoOptionsHTML(id) {
  const est = (p) => Math.max(1, Math.round(buildAutoPlan(p, {}).reduce((a, s) => a + s.est, 0) / 60)) + ' хв';
  return `<div class="modes" style="margin-top:12px">
      <label class="mode" style="cursor:pointer"><h3><input type="radio" name="${id}-prof" value="standard" checked> Стандартна · ≈${est('standard')}</h3>
        <p class="small muted">Тест пам'яті (1 прохід), швидке сканування дисків, CPU 5 хв, GPU 3 хв, відеопам'ять 1 ГБ, частота екрана.</p></label>
      <label class="mode" style="cursor:pointer"><h3><input type="radio" name="${id}-prof" value="thorough"> Ретельна · ≈${est('thorough')}</h3>
        <p class="small muted">Тест пам'яті (2 проходи), сканування дисків, комбінований CPU + GPU 30 хв, відеопам'ять 2 ГБ, частота екрана.</p></label></div>
    <label class="check"><input type="checkbox" id="${id}-bat"> <span>Додати тест розряду батареї (10 хв). Програма подасть звуковий сигнал і попросить від'єднати зарядний пристрій.</span></label>
    <label class="check"><input type="checkbox" id="${id}-net"> <span>Додати тест швидкості інтернету (speed.cloudflare.com; лише випадкові дані, нічого про ноутбук).</span></label>
    <div class="row" style="margin-top:10px"><button class="btn primary big" data-auto="${id}">▶ Запустити автоматичну перевірку</button></div>`;
}

document.addEventListener('click', (e) => {
  const b = e.target.closest('[data-auto]');
  if (!b) return;
  const id = b.dataset.auto;
  const prof = (document.querySelector(`input[name="${id}-prof"]:checked`) || {}).value || 'standard';
  startAuto(prof, { battery: $('#' + id + '-bat').checked, net: $('#' + id + '-net').checked });
});

const AUTO_ICON = { pending: '○', running: '⟳', done: '✓', skipped: '–', failed: '✕', stopped: '■' };
const AUTO_CLS = { pending: '', running: 'info', done: 'ok', skipped: 'warn', failed: 'crit', stopped: 'warn' };
const AUTO_STATUS = { pending: 'очікує', running: 'виконується', done: 'виконано', skipped: 'пропущено', failed: 'помилка', stopped: 'зупинено' };

function autoLive(st) {
  const R = S.running || {};
  const bar = (pct, text) => `<div class="progress" style="margin-top:8px"><div style="width:${Math.min(100, pct || 0).toFixed(1)}%"></div></div><div class="small muted" style="margin-top:4px">${text}</div>`;
  switch (st.id) {
    case 'collect': return S.busy.length ? bar(0, 'Збираються: ' + S.busy.join(', ')) : '';
    case 'ram': return R.ram && R.ram.running ? bar(R.ram.progressPct, `${R.ram.testedBytes ? gb(R.ram.testedBytes) : 'виділення пам\'яті…'} · прохід ${R.ram.pass || 0} · ${esc(R.ram.pattern)} · помилок: ${R.ram.errors}`) : '';
    case 'disk': return R.disk && R.disk.running ? bar(R.disk.progressPct, `Диск ${R.disk.disk}: ${R.disk.progressPct}% · помилок читання: ${R.disk.errors} · повільних блоків: ${R.disk.slow + R.disk.verySlow}`) : '';
    case 'cpu': case 'combined': return R.cpu && R.cpu.running ? bar(100 * R.cpu.elapsed / R.cpu.planned, `${dur(R.cpu.elapsed)} / ${dur(R.cpu.planned)} · помилок CPU: ${R.cpu.errors}`) : '';
    case 'battery': return R.battery && R.battery.running && R.battery.phase === 'running' ? bar(100 * R.battery.elapsed / R.battery.planned, `${dur(R.battery.elapsed)} / ${dur(R.battery.planned)} · заряд ${n0(R.battery.startPct)}% → ${n0(R.battery.pct)}%${has(R.battery.nowW) ? ` · ${R.battery.nowW} Вт` : ''}`) : '';
    case 'net': return R.net && R.net.running ? `<div class="small muted">Етап: ${esc(R.net.stage)}</div>` : '';
  }
  return '';
}

const MANUAL_LEFT = [
  ['periph', 'screen', 'Екран: огляд кольорів (биті пікселі, плями, засвіти)', ['screen.pixels', 'screen.spots', 'screen.backlight']],
  ['periph', 'keyboard', 'Клавіатура: натиснути всі клавіші', ['periph.keyboard']],
  ['periph', 'touchpad', 'Тачпад: рух, кліки, прокрутка', ['periph.touchpad']],
  ['periph', 'camera', 'Вебкамера', ['periph.camera']], ['periph', 'mic', 'Мікрофон', ['periph.mic']],
  ['periph', 'speakers', 'Динаміки та роз\'єм для навушників', ['periph.speakers', 'periph.audiojack']],
  ['periph', 'usb', 'USB-порти (вставити флешку в кожен)', ['periph.usb']], ['periph', 'video', 'HDMI / USB-C (зовнішній монітор)', ['periph.video']],
  ['periph', 'power', 'Роз\'єм живлення (похитати штекер)', ['periph.power']], ['periph', 'wifi', 'Wi-Fi / Bluetooth', ['periph.wifi', 'periph.bluetooth']],
  ['security', '', 'Серійний номер на наклейці й у документах', ['security.label', 'security.docs']],
  ['case', '', 'Огляд корпусу, петель, вентиляторів', ['case.body', 'case.hinges', 'case.repair', 'case.liquid', 'case.screws', 'case.fans', 'case.charger']],
];

VIEWS.auto = {
  shell: () => `<div id="au-need"></div><div id="au-main"></div><div id="au-left"></div>`,
  mount() {
    this.onClick = (e) => {
      const m = e.target.closest('[data-manual]');
      if (m) { if (m.dataset.tab) ptab = m.dataset.tab; go(m.dataset.manual); }
      if (e.target.closest('#auStop')) stopAuto();
    };
    $('#view').addEventListener('click', this.onClick);
  },
  unmount() { $('#view').removeEventListener('click', this.onClick); },
  update() {
    set('au-need', AUTO.need === 'unplug' ? '<div class="notice warn" style="font-size:17px"><b>Від\'єднайте зарядний пристрій зараз.</b> Тест розряду батареї почнеться автоматично. Якщо не від\'єднати протягом 3 хвилин, крок буде пропущено.</div>'
      : AUTO.need === 'replug' ? '<div class="notice ok" style="font-size:17px"><b>Тест батареї завершено — підключіть зарядний пристрій назад.</b></div>' : '');
    if (!AUTO.steps.length) {
      set('au-main', `<div class="card"><h2>Автоматична перевірка однією кнопкою</h2>
        <p>Програма по черзі виконає всі тести, які не потребують участі людини, і наприкінці сформує повний звіт HTML + PDF.</p>
        ${S.admin ? '' : adminNotice('сканування поверхні дисків і перевірка цілісності Windows')}
        ${S.session.consent ? autoOptionsHTML('au') : '<div class="notice warn">Спершу підтвердьте правила перевірки на сторінці «Старт».</div><button class="btn primary" data-nav="start">Перейти до правил</button>'}</div>`);
      set('au-left', '');
      return;
    }
    const steps = AUTO.steps;
    const total = steps.reduce((a, s) => a + s.est, 0);
    const doneEst = steps.reduce((a, s, i) => a + (['done', 'skipped', 'failed', 'stopped'].includes(s.status) ? s.est : s.status === 'running' ? Math.min(s.est, (Date.now() - s.t0) / 1000) : 0), 0);
    const pct = AUTO.running ? Math.min(99, 100 * doneEst / total) : 100;
    const elapsed = ((AUTO.finished || Date.now()) - AUTO.started) / 1000;
    const head = AUTO.running
      ? `<div class="row"><h2 class="grow" style="margin:0">Автоматична перевірка: крок ${AUTO.cur + 1} з ${steps.length}</h2><button class="btn danger" id="auStop">Зупинити</button></div>
         <div class="progress" style="margin-top:12px;height:12px"><div style="width:${pct.toFixed(1)}%"></div></div>
         <div class="row small muted" style="margin-top:6px"><span>Минуло: ${dur(elapsed)}</span><span>Залишилось орієнтовно: ${dur(Math.max(0, total - doneEst))}</span><span class="grow"></span><span>Можна переглядати інші розділи — перевірка триває у фоні.</span></div>`
      : `<h2 style="margin:0">${AUTO.stop ? 'Автоматичну перевірку зупинено' : 'Автоматичну перевірку завершено'}</h2><p class="muted small">Тривалість: ${dur(elapsed)}</p>`;
    const list = `<div class="tile-list" style="margin-top:14px">${steps.map((s, i) => `<div class="tile ${s.status === 'running' ? 'new' : ''}" style="flex-wrap:wrap">
        <span class="badge ${AUTO_CLS[s.status]}" style="min-width:24px;justify-content:center">${s.status === 'running' ? '<span class="spin"></span>' : AUTO_ICON[s.status]}</span>
        <span class="grow"><b>${i + 1}.</b> ${esc(s.title)}${s.note ? `<br><span class="small muted">${esc(s.note)}</span>` : ''}</span>
        <span class="small muted">${s.status === 'pending' ? '≈' + dur(s.est) : s.secs ? dur(s.secs) : AUTO_STATUS[s.status]}</span>
        ${s.status === 'running' ? `<div style="flex-basis:100%">${autoLive(s)}</div>` : ''}</div>`).join('')}</div>`;
    let fin = '';
    if (!AUTO.running) {
      const sum = S.summary;
      const link = (f) => `/reports/${encodeURIComponent(f)}?t=${TOKEN}`;
      const r = AUTO.report;
      fin = `<div class="verdict ${sum.risk}" style="margin-top:16px"><div class="label">${esc(sum.riskLabel)}</div><div>${esc(sum.conclusion)}</div>
          <div class="row small" style="margin-top:8px"><span>Критичних: <b>${sum.crit}</b></span><span>Попереджень: <b>${sum.warn}</b></span><span>Виконано перевірок: <b>${sum.coveredPct}%</b></span></div></div>
        ${r ? `<div class="row" style="margin-top:12px"><a class="btn primary" href="${link(r.html)}" target="_blank">Відкрити звіт HTML</a>${r.pdf ? `<a class="btn" href="${link(r.pdf)}" target="_blank">Відкрити PDF</a>` : ''}<span class="small muted">Збережено в ${esc(S.paths.reports)}</span></div>` : ''}
        <div class="row" style="margin-top:12px"><button class="btn" id="auAgain">Нова автоматична перевірка</button><button class="btn" data-nav="report">Усі висновки та повторне формування звіту</button></div>`;
    }
    set('au-main', `<div class="card">${head}${list}${fin}</div>`);
    const again = $('#auAgain');
    if (again) again.onclick = () => { AUTO.steps = []; refresh(); };
    const left = MANUAL_LEFT.filter(([, , , keys]) => keys.some((k) => !S.session.manual[k]));
    set('au-left', left.length ? `<div class="card"><h2>Що потрібно перевірити вручну</h2>
      <p class="small">Ці перевірки неможливо виконати автоматично: потрібні ваші очі, руки або зовнішні пристрої. ${AUTO.running ? 'Їх можна робити вже зараз, поки триває автоматична перевірка (крім тестів екрана під час тестів відеокарти).' : 'Після них сформуйте звіт ще раз у розділі «Звіт» — він доповниться вашими оцінками.'}</p>
      <div class="tile-list">${left.map(([v, tab, title]) => `<div class="tile"><span class="grow">${esc(title)}</span><button class="btn" data-manual="${v}" data-tab="${tab}">Перейти</button></div>`).join('')}</div></div>` : '');
  },
};

// ------------------------------------------------------------------ Огляд системи
VIEWS.system = {
  shell: () => `
    <div class="card"><div class="section-title"><h2 style="flex:1;margin:0">Ідентифікація та характеристики</h2><span id="sys-btn"></span></div><div id="sys-specs"></div></div>
    <div class="grid2"><div class="card"><h2>Оперативна пам'ять</h2><div id="sys-mem"></div></div>
      <div class="card"><h2>Дисплеї та відеоадаптери</h2><div id="sys-mon"></div></div></div>
    <div class="card"><h2>Порівняння з оголошенням продавця</h2>
      <p class="muted">Введіть характеристики з оголошення — програма порівняє їх з фактичними й позначить незбіги.</p>
      <form class="declared" id="decl">
        <label>Модель<input name="model" placeholder="напр. TUF Gaming F15 FX506HC"></label>
        <label>Процесор<input name="cpu" placeholder="напр. i5-11400H"></label>
        <label>Відеокарта<input name="gpu" placeholder="напр. RTX 3050 4GB"></label>
        <label>Оперативна пам'ять, ГБ<input name="ram" placeholder="16"></label>
        <label>Накопичувач<input name="storage" placeholder="512 GB SSD"></label>
        <label>Екран<input name="screen" placeholder="1920x1080 144Hz"></label>
      </form>
      <div class="row" style="margin-top:12px"><button class="btn primary" id="declSave">Порівняти</button><span class="muted small" id="known"></span></div></div>
    <div class="card"><h2>Висновки</h2><div id="fx"></div></div>`,
  mount() {
    const f = $('#decl');
    for (const [k, v] of Object.entries(S.session.declared || {})) if (f.elements[k]) f.elements[k].value = v;
    $('#declSave').onclick = async () => {
      const body = {};
      for (const el of f.elements) body[el.name] = el.value;
      await api('/api/declared', body);
      if (!data('system')) await api('/api/collect', { modules: ['system', 'storage'] });
      toast('Порівняння оновлено — дивіться висновки нижче.');
      refresh();
    };
  },
  update() {
    const d = data('system');
    set('sys-btn', d ? refreshBtn('system') : '');
    set('known', S.knownFile ? 'Підключено файл known_models.json з відомими конфігураціями.' : '');
    if (!d) { set('sys-specs', placeholder('system', 'характеристики')); set('sys-mem', ''); set('sys-mon', ''); set('fx', findingsHTML(['system'])); return; }
    const c = d.computer || {}, b = d.bios || {}, o = d.os || {};
    const cpus = arr(d.cpu).map((x) => `${esc(x.name)} <span class="muted">— ${n0(x.cores)} ядер / ${n0(x.threads)} потоків, базова ${n0(x.maxMHz)} МГц</span>`).join('<br>');
    const gpus = arr(d.gpu).map((x) => `${esc(x.name)}${x.vram || x.adapterRAM ? ` <span class="muted">— ${gb(x.vram || x.adapterRAM)}</span>` : ''}${x.errorCode ? ` <span class="badge warn">код ${x.errorCode}</span>` : ''}`).join('<br>');
    const memTotal = arr(d.memory).reduce((a, m) => a + (m.capacity || 0), 0);
    set('sys-specs', kv([
      ['Виробник', esc(c.manufacturer)], ['Модель', esc(c.model)], ['Назва продукту', c.productName !== c.model ? esc(c.productName) : ''],
      ['Серія', esc(c.family)], ['SKU', esc(c.sku)], ['Процесор', cpus], ['Відеокарта', gpus],
      ['Оперативна пам\'ять', memTotal ? `${gb(memTotal)} <span class="muted">(доступно Windows: ${gb(c.totalPhysicalMemory || 0)})</span>` : ''],
      ['Материнська плата', esc([d.board && d.board.manufacturer, d.board && d.board.product].filter(Boolean).join(' '))],
      ['BIOS/UEFI', esc([b.vendor, b.version, b.releaseDate ? 'від ' + b.releaseDate.split('T')[0] : ''].filter(Boolean).join(' ')) + (b.firmwareType ? ` <span class="badge">${esc(b.firmwareType)}</span>` : '')],
      ['Windows', esc([o.caption, o.version].filter(Boolean).join(' · ')) + (o.installDate ? ` <span class="muted">встановлено ${esc(o.installDate.split('T')[0])}</span>` : '')],
    ]));
    const mods = arr(d.memory);
    set('sys-mem', mods.length ? `<table class="list"><tr><th>Слот</th><th>Обсяг</th><th>Частота</th><th>Виробник / модель</th></tr>${mods.map((m) =>
      `<tr><td>${esc(m.slot)}</td><td>${gb(m.capacity || 0)}</td><td>${n0(m.configuredSpeed || m.speed)} МГц</td><td>${esc(m.manufacturer)} ${esc(m.part)}</td></tr>`).join('')}</table>
      ${d.memoryArray ? `<p class="muted small" style="margin-top:8px">Слотів на платі: ${n0(d.memoryArray.slots)}; максимум за даними BIOS: ${d.memoryArray.maxCapacityKB ? gb(d.memoryArray.maxCapacityKB * 1024) : '—'}. Розпаяна пам'ять може показуватися як окремий модуль.</p>` : ''}`
      : '<p class="muted">Відомості про модулі пам\'яті недоступні.</p>');
    const mons = arr(d.monitors);
    const modes = arr(d.gpu).filter((g) => g.hRes).map((g) => `${g.hRes}×${g.vRes}, ${g.refresh} Гц <span class="muted">(${esc(g.name)})</span>`);
    set('sys-mon', kv([
      ['Поточний режим', modes.join('<br>')],
      ['Режим у браузері', `${Math.round(screen.width * devicePixelRatio)}×${Math.round(screen.height * devicePixelRatio)} (масштаб ${Math.round(devicePixelRatio * 100)}%)`],
      ...mons.map((m, i) => [`Дисплей ${i + 1}`, `${esc([m.maker, m.name || m.product].filter(Boolean).join(' '))} · ${outName(m.output)}${m.widthCm ? ` · ≈${(Math.hypot(m.widthCm, m.heightCm) / 2.54).toFixed(1)}″` : ''}${m.year ? ` · ${m.year} р.` : ''}`]),
    ]));
    set('fx', findingsHTML(['system'], { emptyText: 'Зауважень немає.' }));
  },
};

// ------------------------------------------------------------------ Процесор і відеокарта
VIEWS.cpugpu = {
  shell: () => `
    <div class="grid2">
      <div class="card"><h2>Тест стабільності процесора</h2>
        <div id="cpu-info" class="muted small"></div>
        <p class="small">Усі ядра виконують однакові обчислення й порівнюють результат з еталоном. Розбіжність — ознака нестабільності; падіння швидкості — ознака перегріву (тротлінгу).</p>
        <div class="row"><select id="cpuDur"><option value="60">1 хвилина</option><option value="120" selected>2 хвилини</option><option value="300">5 хвилин</option><option value="600">10 хвилин</option><option value="1800">30 хвилин</option><option value="3600">60 хвилин</option></select>
          <button class="btn primary" id="cpuStart">Запустити тест CPU</button><button class="btn danger" id="cpuStop" hidden>Зупинити</button></div>
        <label class="check small" style="margin-top:8px"><input type="checkbox" id="cpuComb"> <span>Комбінований тест: CPU + GPU одночасно (максимальне нагрівання; для 30–60 хв виявляє проблеми охолодження й живлення)</span></label>
        <div id="cpu-live" style="margin-top:12px"></div>
        <canvas class="chart" id="cpuChart" style="margin-top:10px;height:160px"></canvas>
        ${legend([['#1f5fbf', 'операцій/с (швидкість)'], ['#d4443a', 'температура, °C (якщо доступна)']])}
        <div id="cpu-last" style="margin-top:12px"></div></div>
      <div class="card"><h2>Тест відеокарти</h2>
        <div id="gpu-info" class="muted small"></div>
        <p class="small">Відкриється повноекранна 3D-сцена (WebGL). Програма вимірює частоту кадрів і періодично перевіряє, чи однакові обчислення дають однаковий результат. Зупинити: кнопка або Esc.</p>
        <p class="small muted">На ноутбуках з двома відеокартами переконайтеся, що тест іде на дискретній: назва адаптера з'явиться під час тесту.</p>
        <div class="row"><select id="gpuDur"><option value="60">1 хвилина</option><option value="120" selected>2 хвилини</option><option value="300">5 хвилин</option><option value="600">10 хвилин</option></select>
          <button class="btn primary" id="gpuStart">Запустити тест GPU</button></div>
        <div id="gpu-last" style="margin-top:12px"></div>
        <h3 style="margin-top:18px">Тест відеопам'яті</h3>
        <p class="small">Відеопам'ять заповнюється контрольними шаблонами й перевіряється: розбіжності означають несправні чипи пам'яті (артефакти, вильоти в іграх). Займає 1–3 хвилини.</p>
        <div class="row"><select id="vramSize"><option value="512">512 МБ</option><option value="1024" selected>1 ГБ</option><option value="2048">2 ГБ</option><option value="3072">3 ГБ</option></select>
          <button class="btn" id="vramStart">Запустити тест відеопам'яті</button></div>
        <div id="vram-last" style="margin-top:12px"></div></div>
    </div>
    <div class="card"><h2>Тест оперативної пам'яті</h2>
      <p class="small">Програма займає більшу частину вільної пам'яті й записує та перевіряє шість шаблонів (адресний, інверсний, «шахівниця», біжучі біти, псевдовипадковий). Будь-яка розбіжність — ознака несправного модуля. Перед тестом закрийте інші програми; Windows може тимчасово працювати повільніше.</p>
      <p class="small muted">Частину пам'яті займає сама Windows, тому перевіряється не вся пам'ять. Для повної перевірки можна додатково запустити вбудований Windows Memory Diagnostic (mdsched.exe) — він працює до завантаження системи.</p>
      <div class="row"><select id="ramPasses"><option value="1" selected>1 прохід</option><option value="2">2 проходи</option><option value="4">4 проходи</option><option value="0">до зупинки (макс. 60 хв)</option></select>
        <button class="btn primary" id="ramStart">Запустити тест пам'яті</button><button class="btn danger" id="ramStop" hidden>Зупинити</button></div>
      <div id="ram-live" style="margin-top:12px"></div>
      <div id="ram-last" style="margin-top:12px"></div></div>
    <div class="card"><div class="section-title"><h2 style="flex:1;margin:0">Стабільність за журналом Windows (30 днів)</h2><span id="ev-btn"></span></div>
      <div id="ev"></div></div>
    <div class="card"><h2>Висновки</h2><div id="fx"></div></div>`,
  mount() {
    sensorsUse('cpugpu', true);
    $('#cpuStart').onclick = async () => {
      const secs = +$('#cpuDur').value;
      const comb = $('#cpuComb').checked;
      const ok = await confirmModal(comb ? 'Запустити комбінований тест CPU + GPU?' : 'Запустити тест процесора?', `<p>Протягом <b>${dur(secs)}</b> ${comb ? 'процесор і відеокарта працюватимуть' : 'процесор працюватиме'} на 100%. Ноутбук нагріється, вентилятори шумітимуть — це нормально. Під час тесту прислухайтеся до вентиляторів: скрегіт чи дзижчання — ознака зношення.</p><p>Тест можна зупинити в будь-який момент${comb ? ' (Esc зупиняє обидва тести)' : ' кнопкою «Зупинити»'}. Обов'язково підключіть зарядний пристрій і не накривайте вентиляційні отвори.</p>`, 'Запустити');
      if (!ok) return;
      try { await api('/api/cpu/start', { seconds: secs, combined: comb }); } catch (e) { toast(e.message); return; }
      loop();
      if (comb) runGpuTest(secs, { combined: true });
    };
    $('#cpuStop').onclick = async () => { await api('/api/cpu/stop', {}); toast('Тест зупинено.'); };
    $('#gpuStart').onclick = async () => {
      const secs = +$('#gpuDur').value;
      const ok = await confirmModal('Запустити тест відеокарти?', `<p>Протягом <b>${dur(secs)}</b> відеокарта працюватиме під високим навантаженням. Екран заповнить анімація.</p><p>Зупинити тест: кнопка «Зупинити» або клавіша <b>Esc</b>.</p>`, 'Запустити');
      if (ok) runGpuTest(secs);
    };
    $('#vramStart').onclick = async () => {
      const mb = +$('#vramSize').value;
      const ok = await confirmModal('Запустити тест відеопам\'яті?', `<p>Буде перевірено до <b>${mb} МБ</b> відеопам'яті (3 проходи). Якщо пам'яті менше — тест використає доступний обсяг. Зупинити: <b>Esc</b>.</p>`, 'Запустити');
      if (ok) runVramTest(mb);
    };
    $('#ramStart').onclick = async () => {
      const passes = +$('#ramPasses').value;
      const ok = await confirmModal('Запустити тест оперативної пам\'яті?', '<p>Програма тимчасово займе більшу частину вільної пам\'яті (залишаючи запас для Windows). Інші програми можуть працювати повільніше. Збережіть роботу в інших програмах.</p><p>Тест можна зупинити кнопкою «Зупинити».</p>', 'Запустити');
      if (!ok) return;
      try { await api('/api/ram/start', { passes, minutes: 60 }); } catch (e) { toast(e.message); return; }
      loop();
    };
    $('#ramStop').onclick = async () => { await api('/api/ram/stop', {}); toast('Тест пам\'яті зупинено.'); };
    this.onSens = () => this.chart();
    document.addEventListener('sensors', this.onSens);
  },
  unmount() { sensorsUse('cpugpu', false); document.removeEventListener('sensors', this.onSens); },
  chart() {
    const st = S && S.cpu;
    const series = (st && st.running ? st.series : (test('cpu') || {}).series) || [];
    const temps = SENS.samples.slice(-series.length || -60).map(maxZone);
    drawChart($('#cpuChart'), [{ data: series, color: '#1f5fbf', min: 0 }, { data: temps, color: '#d4443a', min: 30, max: 105 }], { len: Math.max(series.length, temps.length) });
  },
  update() {
    const d = data('system');
    set('cpu-info', d ? arr(d.cpu).map((c) => `${esc(c.name)} · ${n0(c.cores)} ядер / ${n0(c.threads)} потоків`).join('<br>') : '');
    set('gpu-info', d ? arr(d.gpu).map((g) => esc(g.name)).join('<br>') : '');
    const st = S.cpu, h = heavy();
    $('#cpuStart').hidden = st.running; $('#cpuStop').hidden = !st.running; $('#cpuDur').disabled = st.running; $('#cpuComb').disabled = st.running;
    $('#cpuStart').disabled = !!h && !st.running;
    if (st.running) {
      const s = lastSample();
      const t = maxZone(s);
      set('cpu-live', `<div class="progress"><div style="width:${(100 * st.elapsed / st.planned).toFixed(1)}%"></div></div>
        <div class="row small" style="margin-top:6px"><span>${dur(st.elapsed)} / ${dur(st.planned)}</span><span>Потоків: ${st.workers}</span>
        <span>Помилок: <b style="color:${st.errors ? 'var(--crit)' : 'inherit'}">${st.errors}</b></span>
        ${t ? `<span>Темп.: ${t.toFixed(0)} °C</span>` : ''}${s && has(s.perf) ? `<span>Продуктивність: ${Math.round(s.perf)}%</span>` : ''}</div>`);
    } else set('cpu-live', '');
    const ct = test('cpu');
    set('cpu-last', ct ? `<div class="notice ${ct.errors ? 'crit' : 'info'} small">Останній тест${ct.combined ? ' (комбінований CPU+GPU)' : ''}: ${dur(ct.seconds)}, ${ct.workers} потоків, помилок: ${ct.errors}${has(ct.dropPct) ? `, зміна швидкості: −${Math.max(0, ct.dropPct)}%` : ''}${ct.thermal && has(ct.thermal.maxZoneC) ? `, макс. темп.: ${Math.round(ct.thermal.maxZoneC)} °C` : ''}${ct.completed ? '' : ' (зупинено достроково)'}</div>` : '');
    const gt = test('gpu');
    set('gpu-last', gt ? `<div class="notice ${gt.contextLost || gt.mismatches ? 'crit' : 'info'} small">Останній тест: ${esc(gt.renderer || '')}<br>${dur(gt.seconds)}, середня частота ${n0(gt.avgFps)} кадр/с, мінімальна ${n0(gt.minFps)}, перевірок цілісності: ${n0(gt.checks)}, розбіжностей: ${n0(gt.mismatches)}${gt.contextLost ? ', <b>скидання драйвера!</b>' : ''}${gt.completed ? '' : ' (зупинено достроково)'}</div>` : '');
    const vt = test('vram');
    set('vram-last', vt ? `<div class="notice ${vt.mismatches ? 'crit' : vt.unsupported ? 'warn' : 'info'} small">${vt.unsupported ? 'Тест недоступний: ' + esc(vt.error || '') : `Останній тест: ${n0(vt.mb)} МБ, ${n0(vt.passes)} проходів, розбіжностей: <b>${n0(vt.mismatches)}</b>${vt.contextLost ? ', <b>скидання драйвера!</b>' : ''}${vt.completed ? '' : ' (зупинено достроково)'}<br>${esc(vt.renderer || '')}`}</div>` : '');
    const rs = S.running ? S.running.ram : { running: false };
    $('#ramStart').hidden = rs.running; $('#ramStop').hidden = !rs.running; $('#ramPasses').disabled = rs.running;
    $('#ramStart').disabled = !!h && !rs.running;
    set('ram-live', rs.running ? `<div class="progress"><div style="width:${rs.passes ? rs.progressPct : Math.min(100, rs.elapsed / 36)}%"></div></div>
      <div class="row small" style="margin-top:6px"><span>${dur(rs.elapsed)}</span><span>Тестується: ${rs.testedBytes ? gb(rs.testedBytes) : 'виділення пам\'яті…'}</span><span>Прохід ${rs.pass || 0}${rs.passes ? ' з ' + rs.passes : ''}</span><span>Шаблон: ${esc(rs.pattern)}</span>
      <span>Помилок: <b style="color:${rs.errors ? 'var(--crit)' : 'inherit'}">${rs.errors}</b></span></div>` : '');
    const rt = test('ram');
    set('ram-last', rt ? `<div class="notice ${rt.errors ? 'crit' : 'info'} small">${rt.error ? esc(rt.error) : `Останній тест: ${gb(rt.testedBytes)} (${n0(rt.coveragePct)}% фізичної пам'яті), проходів: ${rt.passesCompleted}, ${dur(rt.seconds)}, помилок: <b>${n0(rt.errors)}</b>${rt.completed ? '' : ' (зупинено достроково)'}`}
      ${arr(rt.errorSamples).length ? `<br>Приклади: ${arr(rt.errorSamples).slice(0, 3).map((e) => `${n0(e.offsetMB)} МБ: очікувалось ${esc(e.expected)}, прочитано ${esc(e.got)}`).join('; ')}` : ''}</div>` : '');
    this.chart();
    const e = data('events');
    set('ev-btn', e ? refreshBtn('events') : '');
    if (!e) set('ev', placeholder('events', 'журнал Windows'));
    else {
      const rows = [
        ['Неочікувані вимкнення (Kernel-Power 41)', e.kernelPower41], ['Некоректне завершення (EventLog 6008)', e.unexpectedShutdown], ['«Сині екрани» (BSOD)', e.bugcheck],
        ['Апаратні помилки WHEA', e.whea], ['Перезапуски відеодрайвера', e.displayTdr], ['Пошкоджені блоки диска', e.diskBadBlock], ['Помилки вводу-виводу диска', { count: ((e.diskIo || {}).count || 0) + ((e.nvme || {}).count || 0) }],
      ];
      const last = [];
      for (const k of ['kernelPower41', 'bugcheck', 'whea', 'displayTdr', 'diskBadBlock', 'diskIo']) for (const x of arr(e[k] && e[k].last)) last.push(x);
      last.sort((a, b) => (a.time < b.time ? 1 : -1));
      set('ev', `<table class="list"><tr><th>Подія</th><th style="width:90px">Кількість</th></tr>${rows.map(([t, v]) => `<tr><td>${t}</td><td>${n0((v || {}).count || 0)}</td></tr>`).join('')}</table>
        <p class="muted small" style="margin-top:8px">Увімкнень системи за період: ${n0((e.boots || {}).count)}. Останнє завантаження: ${esc((e.lastBoot || '').replace('T', ' '))}.</p>
        ${last.length ? `<details><summary>Останні записи (${last.length})</summary><table class="list">${last.slice(0, 12).map((x) => `<tr><td style="white-space:nowrap">${esc(x.time.replace('T', ' '))}</td><td>${esc(x.message || 'Подія ' + x.id)}</td></tr>`).join('')}</table></details>` : ''}`);
    }
    set('fx', findingsHTML(['cpu', 'ram', 'gpu', 'stability']));
  },
};

// ------------------------------------------------------------------ Тест GPU (WebGL2)
const GPU_VS = `#version 300 es
in vec2 p; void main(){ gl_Position = vec4(p, 0.0, 1.0); }`;
const GPU_FS = `#version 300 es
precision highp float;
uniform vec2 res; uniform float t; uniform int iters;
out vec4 o;
void main(){
  vec2 uv = (gl_FragCoord.xy * 2.0 - res) / res.y;
  vec2 z = uv * 1.25;
  vec2 c = vec2(-0.745 + 0.06 * sin(t * 0.31), 0.186 + 0.05 * cos(t * 0.23));
  float m = 0.0;
  for (int i = 0; i < 4000; i++) {
    if (i >= iters) break;
    z = vec2(z.x * z.x - z.y * z.y, 2.0 * z.x * z.y) + c;
    if (dot(z, z) > 16.0) break;
    m += 1.0;
  }
  float acc = 0.0;
  for (int k = 0; k < 1000; k++) {
    if (k >= iters / 3) break;
    acc += sin(float(k) * 0.37 + uv.x * 3.1 + t) * cos(float(k) * 0.11 + uv.y * 2.7);
  }
  vec3 col = 0.5 + 0.5 * cos(vec3(0.0, 0.6, 1.0) + m * 0.07 + t * 0.4 + acc * 0.01);
  o = vec4(col, 1.0);
}`;

async function runGpuTest(seconds, opts = {}) {
  try { await api('/api/gpu/begin', {}); } catch (e) { toast(e.message); return null; }
  let resolveDone;
  const donePromise = new Promise((r) => { resolveDone = r; });
  const ov = $('#overlay');
  ov.innerHTML = `<canvas></canvas><div class="hud"><b>${opts.combined ? 'Комбінований тест CPU + GPU' : 'Тест GPU'}</b><span id="g-r" class="grow"></span><span id="g-s"></span><button id="g-stop">Зупинити (Esc)</button></div>`;
  ov.classList.add('on');
  const canvas = $('canvas', ov);
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  canvas.width = Math.floor(innerWidth * dpr); canvas.height = Math.floor(innerHeight * dpr);
  const res = { seconds: 0, planned: seconds, completed: false, contextLost: false, mismatches: 0, checks: 0, fpsSeries: [], combined: !!opts.combined };
  let stop = false;
  const onKey = (e) => { if (e.key === 'Escape') { e.preventDefault(); stop = true; } };
  document.addEventListener('keydown', onKey);
  $('#g-stop').onclick = () => { stop = true; };
  canvas.addEventListener('webglcontextlost', (e) => { e.preventDefault(); res.contextLost = true; });

  const finish = async () => {
    document.removeEventListener('keydown', onKey);
    ov.classList.remove('on'); ov.innerHTML = '';
    const fps = res.fpsSeries.slice(5); // перші секунди — калібрування
    if (fps.length) {
      res.avgFps = Math.round(fps.reduce((a, b) => a + b, 0) / fps.length);
      res.minFps = Math.min(...fps);
      if (fps.length >= 20) {
        const w = Math.min(10, Math.floor(fps.length / 3));
        const a = fps.slice(0, w).reduce((x, y) => x + y, 0) / w, b = fps.slice(-w).reduce((x, y) => x + y, 0) / w;
        if (a > 0) res.dropPct = Math.round((1 - b / a) * 100);
      }
    }
    res.fpsSeries = res.fpsSeries.slice(-300);
    if (opts.combined && !res.completed) await api('/api/cpu/stop', {}).catch(() => {});
    await api('/api/gpu/end', res).catch(() => {});
    toast(res.contextLost ? 'Тест GPU перервано: відеодрайвер скинувся!' : res.completed ? 'Тест GPU завершено.' : 'Тест GPU зупинено.');
    refresh();
    resolveDone(res);
  };

  const gl = canvas.getContext('webgl2', { powerPreference: 'high-performance', antialias: false });
  if (!gl) { res.unsupported = true; res.error = 'WebGL2 недоступний'; await finish(); return donePromise; }
  const dbg = gl.getExtension('WEBGL_debug_renderer_info');
  res.renderer = dbg ? gl.getParameter(dbg.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER);
  $('#g-r').textContent = res.renderer;
  const sh = (type, src) => { const s = gl.createShader(type); gl.shaderSource(s, src); gl.compileShader(s); if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s)); return s; };
  let prog;
  try {
    prog = gl.createProgram();
    gl.attachShader(prog, sh(gl.VERTEX_SHADER, GPU_VS)); gl.attachShader(prog, sh(gl.FRAGMENT_SHADER, GPU_FS));
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(prog));
  } catch (e) { res.unsupported = true; res.error = String(e.message || e); await finish(); return donePromise; }
  gl.useProgram(prog);
  const buf = gl.createBuffer(); gl.bindBuffer(gl.ARRAY_BUFFER, buf);
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
  const loc = gl.getAttribLocation(prog, 'p'); gl.enableVertexAttribArray(loc); gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 0, 0);
  const uRes = gl.getUniformLocation(prog, 'res'), uT = gl.getUniformLocation(prog, 't'), uIt = gl.getUniformLocation(prog, 'iters');
  // Невеликий буфер для перевірки цілісності: однакові вхідні дані мають давати однакові пікселі.
  const CK = 128;
  const tex = gl.createTexture(); gl.bindTexture(gl.TEXTURE_2D, tex);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, CK, CK, 0, gl.RGBA, gl.UNSIGNED_BYTE, null);
  const fbo = gl.createFramebuffer(); gl.bindFramebuffer(gl.FRAMEBUFFER, fbo);
  gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, tex, 0);
  gl.bindFramebuffer(gl.FRAMEBUFFER, null);
  const pixels = new Uint8Array(CK * CK * 4);
  let refHash = null;
  const check = () => {
    gl.bindFramebuffer(gl.FRAMEBUFFER, fbo); gl.viewport(0, 0, CK, CK);
    gl.uniform2f(uRes, CK, CK); gl.uniform1f(uT, 1.234); gl.uniform1i(uIt, 300);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
    gl.readPixels(0, 0, CK, CK, gl.RGBA, gl.UNSIGNED_BYTE, pixels);
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    let h = 2166136261;
    for (let i = 0; i < pixels.length; i++) { h ^= pixels[i]; h = Math.imul(h, 16777619); }
    if (refHash === null) refHash = h; else { res.checks++; if (h !== refHash) res.mismatches++; }
  };
  check();

  let iters = 200, frames = 0, secFrames = 0, secStart = performance.now();
  const t0 = performance.now();
  const frame = (now) => {
    const el = (now - t0) / 1000;
    if (stop || res.contextLost || gl.isContextLost() || el >= seconds) {
      res.seconds = Math.round(el); res.completed = el >= seconds && !res.contextLost; res.iters = iters;
      finish();
      return;
    }
    gl.viewport(0, 0, canvas.width, canvas.height);
    gl.uniform2f(uRes, canvas.width, canvas.height); gl.uniform1f(uT, el); gl.uniform1i(uIt, iters);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
    frames++; secFrames++;
    if (frames % 90 === 0) check();
    if (now - secStart >= 1000) {
      const fps = Math.round(secFrames * 1000 / (now - secStart));
      res.fpsSeries.push(fps);
      // Калібрування навантаження перші 5 с: ціль ~30 кадр/с (без ризику «зависання» драйвера).
      if (el < 5) { if (fps < 24) iters = Math.max(16, Math.floor(iters * 0.75)); else if (fps > 45) iters = Math.min(4000, Math.floor(iters * 1.35)); }
      secFrames = 0; secStart = now;
      $('#g-s').textContent = `${fps} кадр/с · ${Math.round(el)} / ${seconds} с · перевірок: ${res.checks}, розбіжностей: ${res.mismatches}`;
    }
    requestAnimationFrame(frame);
  };
  requestAnimationFrame(frame);
  return donePromise;
}

// ------------------------------------------------------------------ Тест відеопам'яті (WebGL2)
const VRAM_PAT = `
uvec4 pat(uvec2 p, uint seed) {
  uint x = p.x * 0x9E3779B1u ^ p.y * 0x85EBCA77u ^ seed;
  x ^= x >> 15u; x *= 0x2C1B3C6Du; x ^= x >> 12u; x *= 0x297A2D39u; x ^= x >> 15u;
  return uvec4(x, ~x, x ^ 0xAAAAAAAAu, (x << 7u) | (x >> 25u));
}`;
const VRAM_FILL = `#version 300 es
precision highp float; precision highp int;
uniform uint seed; out uvec4 o;
${VRAM_PAT}
void main(){ o = pat(uvec2(gl_FragCoord.xy), seed); }`;
const VRAM_CHECK = `#version 300 es
precision highp float; precision highp int; precision highp usampler2D;
uniform usampler2D tx; uniform uint seed; out vec4 o;
${VRAM_PAT}
void main(){
  uvec2 b = uvec2(gl_FragCoord.xy) * 16u; uint bad = 0u;
  for (int j = 0; j < 16; j++) for (int i = 0; i < 16; i++) {
    uvec2 p = b + uvec2(i, j);
    if (texelFetch(tx, ivec2(p), 0) != pat(p, seed)) bad++;
  }
  o = vec4(float(min(bad, 255u)) / 255.0, 0.0, 0.0, 1.0);
}`;

async function runVramTest(targetMB) {
  const ov = $('#overlay');
  ov.innerHTML = `<div class="hud" style="position:absolute;inset:auto 0 auto 0;top:40%;justify-content:center;flex-direction:column;gap:12px;text-align:center">
    <b style="font-size:22px">Тест відеопам'яті</b><span id="v-r" class="small"></span><span id="v-s"></span><div class="progress" style="width:60%"><div id="v-p" style="width:0"></div></div><button id="v-stop">Зупинити (Esc)</button></div>`;
  ov.classList.add('on');
  const res = { mb: 0, passes: 0, mismatches: 0, completed: false, contextLost: false };
  let stop = false;
  const onKey = (e) => { if (e.key === 'Escape') { e.preventDefault(); stop = true; } };
  document.addEventListener('keydown', onKey);
  $('#v-stop').onclick = () => { stop = true; };
  const t0 = performance.now();
  const textures = [];
  const canvas = document.createElement('canvas'); canvas.width = 64; canvas.height = 64;
  canvas.addEventListener('webglcontextlost', (e) => { e.preventDefault(); res.contextLost = true; });
  const finish = async () => {
    document.removeEventListener('keydown', onKey);
    res.seconds = Math.round((performance.now() - t0) / 1000);
    ov.classList.remove('on'); ov.innerHTML = '';
    if (gl) { for (const t of textures) gl.deleteTexture(t); const lose = gl.getExtension('WEBGL_lose_context'); if (lose) lose.loseContext(); }
    await api('/api/test', { name: 'vram', result: res }).catch(() => {});
    toast(res.mismatches ? 'Тест відеопам\'яті виявив помилки!' : 'Тест відеопам\'яті завершено.');
    refresh();
  };
  const gl = canvas.getContext('webgl2', { powerPreference: 'high-performance', antialias: false, preserveDrawingBuffer: false });
  if (!gl) { res.unsupported = true; res.error = 'WebGL2 недоступний'; await finish(); return res; }
  const dbg = gl.getExtension('WEBGL_debug_renderer_info');
  res.renderer = dbg ? gl.getParameter(dbg.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER);
  $('#v-r').textContent = res.renderer;
  const mk = (fs) => {
    const p = gl.createProgram();
    for (const [type, src] of [[gl.VERTEX_SHADER, GPU_VS], [gl.FRAGMENT_SHADER, fs]]) {
      const sh = gl.createShader(type); gl.shaderSource(sh, src); gl.compileShader(sh);
      if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(sh));
      gl.attachShader(p, sh);
    }
    gl.linkProgram(p);
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(p));
    return p;
  };
  let fill, chk;
  try { fill = mk(VRAM_FILL); chk = mk(VRAM_CHECK); } catch (e) { res.unsupported = true; res.error = String(e.message || e); await finish(); return res; }
  const vb = gl.createBuffer(); gl.bindBuffer(gl.ARRAY_BUFFER, vb);
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
  for (const p of [fill, chk]) { const l = gl.getAttribLocation(p, 'p'); gl.enableVertexAttribArray(l); gl.vertexAttribPointer(l, 2, gl.FLOAT, false, 0, 0); }
  const SZ = 1024; // одна текстура RGBA32UI 1024×1024 = 16 МБ
  const fbo = gl.createFramebuffer();
  const out = gl.createTexture(); gl.bindTexture(gl.TEXTURE_2D, out);
  gl.texStorage2D(gl.TEXTURE_2D, 1, gl.RGBA8, 64, 64);
  const outFbo = gl.createFramebuffer(); gl.bindFramebuffer(gl.FRAMEBUFFER, outFbo);
  gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, out, 0);
  const px = new Uint8Array(64 * 64 * 4);
  const uFill = gl.getUniformLocation(fill, 'seed'), uChk = gl.getUniformLocation(chk, 'seed'), uTx = gl.getUniformLocation(chk, 'tx');
  const tick = () => new Promise((r) => setTimeout(r, 0));
  const status = (t, pct) => { $('#v-s').textContent = t; $('#v-p').style.width = pct + '%'; };
  const fillTex = (i, pass) => {
    gl.bindFramebuffer(gl.FRAMEBUFFER, fbo);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, textures[i], 0);
    gl.viewport(0, 0, SZ, SZ); gl.useProgram(fill); gl.uniform1ui(uFill, (i * 7919 + pass * 104729 + 1) >>> 0);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
  };
  // Виділення: по 16 МБ, доки не досягнемо цілі або драйвер не відмовить.
  const want = Math.floor(targetMB / 16);
  for (let i = 0; i < want && !stop && !res.contextLost; i++) {
    const t = gl.createTexture(); gl.bindTexture(gl.TEXTURE_2D, t);
    gl.texStorage2D(gl.TEXTURE_2D, 1, gl.RGBA32UI, SZ, SZ);
    // Цілочисельна текстура «неповна» з фільтром за замовчуванням — texelFetch повертав би нулі.
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST); gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
    if (gl.getError() !== gl.NO_ERROR) { gl.deleteTexture(t); break; }
    textures.push(t);
    fillTex(textures.length - 1, 0);
    if (gl.getError() !== gl.NO_ERROR) { textures.pop(); gl.deleteTexture(t); break; }
    if (i % 8 === 7) { gl.finish(); status(`Виділення пам'яті: ${textures.length * 16} МБ`, 100 * i / want / 4); await tick(); }
  }
  res.mb = textures.length * 16;
  if (!textures.length) { res.unsupported = true; res.error = 'Не вдалося виділити відеопам\'ять'; await finish(); return res; }
  const PASSES = 3;
  for (let pass = 0; pass < PASSES && !stop && !res.contextLost; pass++) {
    if (pass > 0) for (let i = 0; i < textures.length && !stop; i++) { fillTex(i, pass); if (i % 16 === 15) { gl.finish(); await tick(); } }
    gl.finish();
    for (let i = 0; i < textures.length && !stop && !res.contextLost; i++) {
      gl.bindFramebuffer(gl.FRAMEBUFFER, outFbo); gl.viewport(0, 0, 64, 64);
      gl.useProgram(chk); gl.activeTexture(gl.TEXTURE0); gl.bindTexture(gl.TEXTURE_2D, textures[i]); gl.uniform1i(uTx, 0);
      gl.uniform1ui(uChk, (i * 7919 + pass * 104729 + 1) >>> 0);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
      gl.readPixels(0, 0, 64, 64, gl.RGBA, gl.UNSIGNED_BYTE, px);
      for (let k = 0; k < px.length; k += 4) res.mismatches += px[k];
      if (i % 4 === 3) { status(`Прохід ${pass + 1}/${PASSES} · перевірено ${(i + 1) * 16} з ${res.mb} МБ · розбіжностей: ${res.mismatches}`, 25 + 75 * (pass + (i + 1) / textures.length) / PASSES); await tick(); }
    }
    if (!stop && !res.contextLost) res.passes = pass + 1;
  }
  res.completed = res.passes === PASSES;
  await finish();
  return res;
}

// ------------------------------------------------------------------ SSD / HDD
VIEWS.storage = {
  shell: () => `<div id="sto-admin"></div><div class="section-title"><span class="grow"></span><span id="sto-btn"></span></div><div id="sto"></div>
    <div class="card"><h2>Висновки</h2><div id="fx"></div>
    <p class="muted small" style="margin-top:10px">Програма лише читає SMART-дані: не змінює розділи, не форматує диск і не виконує руйнівних тестів. Показники ресурсу можуть відрізнятися залежно від виробника.</p></div>`,
  update() {
    set('sto-admin', adminNotice('детальні SMART-показники'));
    const d = data('storage');
    set('sto-btn', d ? refreshBtn('storage') : '');
    if (!d) { set('sto', `<div class="card">${placeholder('storage', 'накопичувачі')}</div>`); set('fx', ''); return; }
    const smart = d.smart || {};
    set('sto', arr(d.disks).map((k) => {
      const sm = smart[String(k.number)] || {};
      let body = '';
      if (sm.ok && sm.type === 'nvme') {
        body = kv([
          ['Критичні попередження', sm.criticalWarning ? `<b style="color:var(--crit)">так (код ${sm.criticalWarning})</b>` : 'немає'],
          ['Використано ресурсу', `${sm.percentageUsed}%`], ['Резервна область', `${sm.availableSpare}% (поріг ${sm.spareThreshold}%)`],
          ['Температура', has(sm.temperature) ? `${sm.temperature} °C` : ''], ['Записано', tbw(sm.bytesWritten)], ['Прочитано', tbw(sm.bytesRead)],
          ['Напрацювання', `${n0(sm.powerOnHours)} год`], ['Увімкнень', n0(sm.powerCycles)], ['Некоректних вимкнень', n0(sm.unsafeShutdowns)],
          ['Помилки носія', n0(sm.mediaErrors)], ['Записів у журналі помилок', n0(sm.errorLogEntries)],
        ]);
      } else if (sm.ok && sm.type === 'ata') {
        body = `<table class="list"><tr><th>ID</th><th>Атрибут</th><th>Значення</th><th>Найгірше</th><th>Raw</th></tr>${arr(sm.attributes).map((a) =>
          `<tr><td>${a.id}</td><td>${esc(a.name)}</td><td>${a.current}</td><td>${a.worst}</td><td>${n0(a.raw)}</td></tr>`).join('')}</table>`;
      } else if (k.reliability) {
        const r = k.reliability;
        body = kv([['Температура', has(r.temperature) ? r.temperature + ' °C' : ''], ['Знос', has(r.wear) ? r.wear + '%' : ''], ['Напрацювання', has(r.powerOnHours) ? n0(r.powerOnHours) + ' год' : ''],
          ['Невиправні помилки читання', n0(r.readErrorsUncorrected)], ['Невиправні помилки запису', n0(r.writeErrorsUncorrected)]]) + `<p class="muted small">SMART: ${esc(sm.error || 'недоступний')}. Показано дані Windows Storage Reliability.</p>`;
      } else body = `<p class="muted">${esc(sm.error || 'Детальні показники недоступні.')}</p>`;
      const hb = { healthy: 'ok', warning: 'warn', unhealthy: 'crit' }[(k.health || '').toLowerCase()] || '';
      return `<div class="card"><div class="row" style="margin-bottom:10px"><h2 style="margin:0" class="grow">${esc(k.model || k.name)} · ${dgb(k.size || 0)}</h2>
        <span class="badge">${esc(k.busType || '')}</span><span class="badge">${esc(k.mediaType || '')}</span>
        ${k.isLaunchDisk ? '<span class="badge info">флешка з програмою</span>' : `<span class="badge ${hb}">Windows: ${esc(k.health || '—')}</span>`}</div>
        ${k.isLaunchDisk ? '<p class="muted">Не входить в оцінку.</p>' : body}
        ${k.serial && !k.isLaunchDisk ? `<p class="muted small" style="margin-top:6px">Серійний номер: ${esc(k.serial)} · прошивка ${esc(k.firmware || '—')}</p>` : ''}
        ${k.isLaunchDisk || (k.busType || '').toUpperCase() === 'USB' ? '' : scanHTML(k)}</div>`;
    }).join(''));
    set('fx', findingsHTML(['storage']));
  },
};

function zoneBars(zones) {
  const z = arr(zones);
  const vals = z.filter((v) => v > 0).sort((a, b) => a - b);
  if (!vals.length) return '';
  const med = vals[Math.floor(vals.length / 2)], max = Math.max(...vals);
  return `<div class="zbars" title="Швидкість читання по зонах диска (від початку до кінця)">${z.map((v) => `<i class="${!v ? 'none' : v < med * 0.3 ? 'low' : ''}" style="height:${v ? Math.max(2, 100 * v / max) : 0}%"></i>`).join('')}</div>
    <div class="row small muted"><span>початок диска</span><span class="grow"></span><span>типово ${n0(med)} МБ/с, макс. ${n0(max)} МБ/с</span><span class="grow"></span><span>кінець диска</span></div>`;
}

function scanHTML(k) {
  const run = S.running && S.running.disk;
  const mine = run && run.running && run.disk === k.number;
  const t = test('disk' + k.number);
  let out = `<div class="scan"><h3 style="margin:0 0 6px">Сканування поверхні (лише читання)</h3>
    <p class="small muted">Диск читається блоками й нічого не записується. Помилки читання та дуже повільні ділянки — ознаки пошкоджених секторів. Швидке сканування: ≈1–3 хв (1024 точки по всьому диску); повне: увесь диск, від 5 хв (SSD) до кількох годин (HDD).${S.admin ? '' : ' <b>Потрібні права адміністратора.</b>'}</p>`;
  if (mine) {
    out += `<div class="progress"><div style="width:${run.progressPct}%"></div></div>
      <div class="row small" style="margin-top:6px"><span>${run.mode === 'full' ? 'Повне' : 'Швидке'}: ${run.progressPct}%</span><span>${dur(run.elapsed)}</span><span>Помилок читання: <b style="color:${run.errors ? 'var(--crit)' : 'inherit'}">${run.errors}</b></span><span>Повільних блоків: ${run.slow + run.verySlow}</span>
      <button class="btn danger" data-act="diskStop">Зупинити</button></div>${zoneBars(run.zones)}`;
  } else {
    const dis = heavy() ? 'disabled' : '';
    out += `<div class="row"><button class="btn primary" data-act="diskScan" data-disk="${k.number}" data-mode="quick" ${dis}>Швидке сканування</button><button class="btn" data-act="diskScan" data-disk="${k.number}" data-mode="full" ${dis}>Повне сканування</button>${S.admin ? '' : '<button class="btn" data-act="elevate">Перезапустити з правами адміністратора</button>'}</div>`;
  }
  if (t && !mine) {
    out += `<div class="notice ${t.errors ? 'crit' : t.verySlow >= 5 ? 'warn' : 'info'} small" style="margin-top:10px">Останнє ${t.mode === 'full' ? 'повне' : 'швидке'} сканування: прочитано ${tbw(t.readBytes)} за ${dur(t.seconds)} (${n0(t.coverage)}%), помилок читання: <b>${n0(t.errors)}</b>, повільних блоків (&gt;0,5 с): ${n0(t.slow)}, дуже повільних (&gt;2 с): ${n0(t.verySlow)}, середня швидкість ${n0(t.avgMBs)} МБ/с${t.completed ? '' : ' (зупинено достроково)'}</div>${zoneBars(t.zones)}`;
  }
  return out + '</div>';
}

ACTIONS.diskScan = async (el) => {
  const mode = el.dataset.mode;
  const ok = await confirmModal(mode === 'full' ? 'Повне сканування поверхні' : 'Швидке сканування поверхні', `<p>Диск буде прочитано ${mode === 'full' ? '<b>повністю</b> (для HDD це може тривати кілька годин)' : 'у 1024 точках по всій поверхні'}. Запис на диск не виконується, дані власника не змінюються й не відкриваються.</p><p>Сканування можна зупинити будь-коли.</p>`, 'Запустити');
  if (!ok) return;
  await api('/api/disk/start', { disk: +el.dataset.disk, mode });
  loop();
};
ACTIONS.diskStop = async () => { await api('/api/disk/stop', {}); toast('Сканування зупинено.'); };

// ------------------------------------------------------------------ Акумулятор
VIEWS.battery = {
  shell: () => `<div class="grid2"><div class="card"><div class="section-title"><h2 style="flex:1;margin:0">Стан акумулятора</h2><span id="bat-btn"></span></div><div id="bat"></div></div>
    <div class="card"><h2>Живлення зараз</h2><div id="bat-live"><p class="muted">Очікуємо дані…</p></div>
    <p class="muted small" style="margin-top:8px">Відключіть і знову підключіть адаптер: статус має змінитися протягом кількох секунд.</p></div></div>
    <div class="card"><h2>Тест розряду батареї</h2>
      <p class="small">Показники зносу з контролера можуть бути неточними або навіть підробленими. Цей тест вимірює реальну поведінку батареї: від'єднайте зарядний пристрій, і програма зафіксує фактичне споживання, витрачену ємність, стрибки відсотка заряду та орієнтовний час автономної роботи.</p>
      <p class="small muted">Під час тесту можна користуватися ноутбуком у звичайному режимі (браузер, відео). Для повнішої картини запустіть паралельно тест GPU — побачите автономність під навантаженням. Тест зупиняється сам, якщо заряд опуститься до 7%.</p>
      <div class="row" id="batCtl"><select id="batDur"><option value="5">5 хвилин</option><option value="10" selected>10 хвилин</option><option value="20">20 хвилин</option><option value="30">30 хвилин</option></select>
        <button class="btn primary" id="batStart">Почати тест розряду</button><button class="btn danger" id="batStop" hidden>Зупинити</button></div>
      <div id="bat-test" style="margin-top:12px"></div></div>
    <div class="card"><h2>Висновки</h2><div id="fx"></div></div>`,
  mount() {
    sensorsUse('battery', true); this.onSens = () => this.live(); document.addEventListener('sensors', this.onSens);
    $('#batStart').onclick = async () => {
      const ok = await confirmModal('Почати тест розряду?', '<p>Після запуску <b>від\'єднайте зарядний пристрій</b> — вимірювання почнеться автоматично. Підключіть його знову після завершення тесту.</p><p>Переконайтеся, що заряд батареї не нижчий за 30%.</p>', 'Почати');
      if (!ok) return;
      try { await api('/api/battery/start', { minutes: +$('#batDur').value }); } catch (e) { toast(e.message); return; }
      loop();
    };
    $('#batStop').onclick = async () => { await api('/api/battery/stop', {}); toast('Тест розряду зупинено.'); };
  },
  unmount() { sensorsUse('battery', false); document.removeEventListener('sensors', this.onSens); },
  testView() {
    const bs = (S.running && S.running.battery) || { running: false };
    $('#batStart').hidden = bs.running; $('#batStop').hidden = !bs.running; $('#batDur').disabled = bs.running;
    $('#batStart').disabled = !!heavy() && !bs.running;
    let html = '';
    if (bs.running && bs.phase === 'waiting') html = `<div class="notice warn"><b>Від'єднайте зарядний пристрій.</b> Очікуємо переходу на живлення від батареї… (${dur(bs.waiting)})</div>`;
    else if (bs.running) {
      html = `<div class="progress"><div style="width:${Math.min(100, 100 * bs.elapsed / bs.planned).toFixed(1)}%"></div></div>
        <div class="row small" style="margin-top:6px"><span>${dur(bs.elapsed)} / ${dur(bs.planned)}</span><span>Заряд: ${n0(bs.startPct)}% → ${n0(bs.pct)}%</span><span>Витрачено: ${n0(bs.mwhDrop)} mWh</span>
        ${has(bs.nowW) ? `<span>Зараз: ${bs.nowW} Вт</span>` : ''}${has(bs.avgW) ? `<span>Середнє: ${bs.avgW} Вт</span>` : ''}</div>`;
    }
    const t = test('battery');
    if (t && !bs.running) {
      if (t.notUnplugged) html += '<div class="notice info small">Останній тест: зарядний пристрій не від\'єднали — вимірювання не виконано.</div>';
      else html += `<div class="notice ${arr(t.jumps).length ? 'warn' : 'info'} small">Останній тест: ${dur(t.seconds)}, заряд ${n0(t.startPct)}% → ${n0(t.endPct)}%, витрачено ${n0(t.mwhDrop)} mWh, середнє споживання <b>${t.avgW} Вт</b>${has(t.estRuntimeMin) ? `, орієнтовна автономність <b>${dur(t.estRuntimeMin * 60)}</b>` : ''}${arr(t.jumps).length ? `, <b>стрибків заряду: ${arr(t.jumps).length}</b>` : ''}${t.reconnect ? ' (живлення підключено достроково)' : t.completed ? '' : ' (зупинено достроково)'}</div>`;
    }
    set('bat-test', html);
  },
  live() {
    const s = lastSample();
    if (!s || !s.bat) { set('bat-live', '<p class="muted">Дані про живлення недоступні.</p>'); return; }
    const b = s.bat;
    set('bat-live', kv([
      ['Адаптер', b.online ? '<span class="badge ok">підключено</span>' : '<span class="badge">не підключено</span>'],
      ['Стан', b.charging ? 'заряджається' : b.discharging ? 'розряджається' : 'не заряджається'],
      ['Рівень заряду', has(s.batPct) ? s.batPct + '%' : ''],
      ['Потужність заряду', b.charging && b.chargeRate ? (b.chargeRate / 1000).toFixed(1) + ' Вт' : ''],
      ['Споживання від батареї', b.discharging && b.dischargeRate ? (b.dischargeRate / 1000).toFixed(1) + ' Вт' : ''],
      ['Напруга', b.voltage ? (b.voltage / 1000).toFixed(2) + ' В' : ''],
    ]));
  },
  update() {
    const d = data('battery');
    set('bat-btn', d ? refreshBtn('battery') : '');
    this.live();
    this.testView();
    if (!d) { set('bat', placeholder('battery', 'акумулятор')); set('fx', ''); return; }
    const rep = (d.report && arr(d.report.batteries)[0]) || {};
    const w = arr(d.wmi)[0] || {};
    const design = rep.design || w.design, full = rep.full || w.full, cycles = rep.cycles || w.cycles;
    if (!design) { set('bat', '<p class="muted">Контролер батареї не повідомляє ємність' + (arr(d.win32).length ? '.' : ', або акумулятор не виявлено.') + '</p>'); }
    else {
      const health = Math.max(0, Math.min(100, Math.round(full / design * 100)));
      const col = health >= 80 ? 'var(--ok)' : health >= 55 ? 'var(--warn)' : 'var(--crit)';
      set('bat', `<div class="gauge"><div class="ring" style="background:conic-gradient(${col} ${health * 3.6}deg,#e6e9ed 0)"><div><span><b>${health}%</b><span class="small muted">від нової</span></span></div></div>
        <div>${kv([['Проєктна ємність', n0(design) + ' mWh'], ['Поточна максимальна', n0(full) + ' mWh'], ['Знос', Math.max(0, 100 - health) + '%'],
          ['Цикли заряджання', cycles ? n0(cycles) : 'не повідомляється'], ['Виробник', esc(rep.manufacturer || w.manufacturer)], ['Модель / ID', esc(rep.id || w.deviceName)], ['Хімія', esc(rep.chemistry)]])}</div></div>
        <p class="muted small" style="margin-top:10px">Приклад: проєктна 60 000 mWh і поточна 48 000 mWh означають знос ≈20%. Це орієнтовний показник, а не гарантія часу автономної роботи.</p>`);
    }
    set('fx', findingsHTML(['battery']));
  },
};

// ------------------------------------------------------------------ Екран і периферія
const PTABS = [
  ['screen', 'Екран', ['screen.pixels', 'screen.spots', 'screen.backlight']], ['keyboard', 'Клавіатура', ['periph.keyboard']], ['touchpad', 'Тачпад', ['periph.touchpad']],
  ['camera', 'Камера', ['periph.camera']], ['mic', 'Мікрофон', ['periph.mic']], ['speakers', 'Звук', ['periph.speakers', 'periph.audiojack']], ['wifi', 'Wi-Fi', ['periph.wifi']], ['network', 'Мережа', ['periph.ethernet']],
  ['bluetooth', 'Bluetooth', ['periph.bluetooth']], ['usb', 'USB-порти', ['periph.usb']], ['video', 'HDMI / USB-C', ['periph.video']], ['power', 'Живлення', ['periph.power']],
];
let ptab = 'screen';
const TABS = {};

VIEWS.periph = {
  shell: () => `<div class="tabs" id="ptabs"></div><div id="ptab"></div>
    <div class="card"><h2>Висновки по периферії</h2><div id="fx"></div></div>`,
  mount() { this.openTab(ptab); },
  unmount() { const t = TABS[ptab]; if (t && t.unmount) t.unmount(); },
  openTab(id) {
    const old = TABS[ptab];
    if (old && old.unmount && $('#ptab').dataset.tab === ptab) old.unmount();
    ptab = id;
    const t = TABS[id], def = PTABS.find((x) => x[0] === id);
    $('#ptab').innerHTML = `<div class="card">${t.shell()}</div><div class="card"><h2>Ваша оцінка</h2>${manualHTML(def[2])}</div>`;
    $('#ptab').dataset.tab = id;
    if (t.mount) t.mount();
    this.update();
    syncManual($('#ptab'));
  },
  update() {
    const tabs = PTABS.map(([id, title, keys]) => {
      let w = null;
      for (const k of keys) { const m = S.session.manual[k]; if (m) { const s = { ok: 'ok', minor: 'warn', major: 'crit' }[m.status]; if (s && (!w || SEV_RANK[s] > SEV_RANK[w])) w = s; } }
      return `<button data-ptab="${id}" class="${ptab === id ? 'active' : ''}"><span class="dot ${w || ''}"></span>${title}</button>`;
    }).join('');
    set('ptabs', tabs);
    $$('[data-ptab]').forEach((b) => { b.onclick = () => this.openTab(b.dataset.ptab); });
    const t = TABS[ptab];
    if (t.update) t.update();
    set('fx', findingsHTML(['screen', 'periph']));
  },
};

// --- Екран
TABS.screen = {
  shell: () => `<h2>Тест екрана</h2>
    <p>Екран по черзі заповниться кольорами: білий, чорний, червоний, зелений, синій, сірий і градієнт. Уважно огляньте всю площу.</p>
    <ul class="rules small"><li><b>Биті пікселі</b> — точки, що не світяться (видно на білому) або світяться постійно (видно на чорному).</li>
      <li><b>Застряглі пікселі</b> — кольорові точки на однотонному фоні.</li><li><b>Засвіти</b> — світлі плями біля країв на чорному фоні (краще дивитися в темряві).</li>
      <li><b>Плями та смуги</b> — нерівномірні ділянки на сірому, смуги на градієнті.</li></ul>
    <p class="small muted">Керування: клік, пробіл або → — наступний колір; ← — попередній; Esc — вихід.</p>
    <button class="btn primary big" id="scrStart">Почати тест екрана</button>
    <h3 style="margin-top:20px">Частота оновлення та шлейфи</h3>
    <p class="small">Програма вимірює фактичну частоту оновлення (Гц) і порівнює її із заявленою. Під час вимірювання по екрану рухається білий квадрат: розмиті «хвости» за ним — ознака повільної матриці; мерехтіння — можливий ШІМ підсвічування.</p>
    <div class="row"><button class="btn" id="hzStart">Виміряти частоту оновлення</button><span id="hzRes"></span></div>`,
  mount() { $('#scrStart').onclick = runScreenTest; $('#hzStart').onclick = runRefreshTest; },
  update() {
    const t = test('refresh');
    set('hzRes', t ? `<span class="badge ${t.declaredHz && t.measuredHz < t.declaredHz * 0.85 ? 'warn' : 'ok'}">Виміряно: ${n0(t.measuredHz)} Гц${t.declaredHz ? ` (заявлено ${n0(t.declaredHz)} Гц)` : ''}${t.droppedPct > 5 ? `, пропущено ${n0(t.droppedPct)}% кадрів` : ''}</span>` : '');
  },
};

function declaredHz() {
  const m = /(\d{2,3})\s*(hz|гц)/i.exec((S.session.declared || {}).screen || '');
  if (m) return +m[1];
  const d = data('system');
  const v = d ? Math.max(0, ...arr(d.gpu).map((g) => g.maxRefresh || 0)) : 0;
  return v || null;
}

function runRefreshTest() {
  return new Promise((resolveDone) => {
  const ov = $('#overlay');
  ov.innerHTML = '<div style="position:absolute;inset:0;background:#000"></div><div class="mover" id="mv"></div><div class="screen-hint" id="hzHint" style="opacity:1">Вимірювання частоти оновлення… Не рухайте мишу. Стежте за квадратом: чи є за ним шлейф. Esc — вихід.</div>';
  ov.classList.add('on');
  if (ov.requestFullscreen) ov.requestFullscreen().catch(() => {});
  const ts = [];
  let stop = false;
  const key = (e) => { if (e.key === 'Escape') { e.preventDefault(); stop = true; } };
  document.addEventListener('keydown', key);
  const t0 = performance.now();
  const frame = (now) => {
    ts.push(now);
    const el = (now - t0) / 1000;
    const mv = $('#mv');
    if (mv) mv.style.left = ((el * 900) % (innerWidth + 120) - 120) + 'px';
    if (!stop && el < 6) { requestAnimationFrame(frame); return; }
    document.removeEventListener('keydown', key);
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    ov.classList.remove('on'); ov.innerHTML = '';
    const iv = [];
    for (let i = 1; i < ts.length; i++) if (ts[i] - t0 > 1000) iv.push(ts[i] - ts[i - 1]); // першу секунду пропускаємо (вхід у повноекранний режим)
    if (iv.length < 30) { toast('Замало даних для вимірювання.'); resolveDone(null); return; }
    const sorted = iv.slice().sort((a, b) => a - b);
    const med = sorted[Math.floor(sorted.length / 2)];
    const hz = Math.round(1000 / med);
    const dropped = Math.round(100 * iv.filter((x) => x > med * 1.5).length / iv.length);
    const result = { measuredHz: hz, declaredHz: declaredHz(), droppedPct: dropped, frames: iv.length, browserWidth: Math.round(screen.width * devicePixelRatio), browserHeight: Math.round(screen.height * devicePixelRatio) };
    api('/api/test', { name: 'refresh', result }).then(() => { toast(`Частота оновлення: ${hz} Гц`); refresh(); }).catch((e) => toast(e.message)).finally(() => resolveDone(stop ? null : result));
  };
  setTimeout(() => requestAnimationFrame(frame), 300);
  });
}

function runScreenTest() {
  const colors = [['#ffffff', 'Білий'], ['#000000', 'Чорний'], ['#ff0000', 'Червоний'], ['#00ff00', 'Зелений'], ['#0000ff', 'Синій'], ['#808080', 'Сірий 50%'], ['#202020', 'Темно-сірий: плями, засвіти, «хмари» підсвічування'], ['linear-gradient(90deg,#000,#fff)', 'Градієнт: шукайте смуги та сходинки'],
    ['linear-gradient(90deg,#000,#f00 33%,#0f0 66%,#00f)', 'Кольоровий градієнт: різкі переходи — проблема матриці'], ['repeating-conic-gradient(#000 0 25%,#fff 0 50%) 0 0/2px 2px', 'Дрібна шахівниця: мерехтіння, муар, «тремтіння» — ознака дефекту'],
    ['linear-gradient(#fff,#fff) center/100% 1px no-repeat,linear-gradient(#fff,#fff) center/1px 100% no-repeat,#000', 'Хрест: перевірте, чи не обрізано краї та чи немає смуг']];
  const ov = $('#overlay');
  let i = 0, maxShown = 0, hintTimer;
  ov.innerHTML = '<div id="scr" style="position:absolute;inset:0;cursor:none"></div><div class="screen-hint" id="scrHint"></div>';
  ov.classList.add('on');
  const show = () => {
    $('#scr').style.background = colors[i][0];
    maxShown = Math.max(maxShown, i + 1);
    const h = $('#scrHint');
    h.textContent = `${i + 1}/${colors.length} · ${colors[i][1]} · клік / → — далі, Esc — вихід`;
    h.style.opacity = 1; clearTimeout(hintTimer); hintTimer = setTimeout(() => { h.style.opacity = 0; }, 1800);
  };
  const end = async () => {
    document.removeEventListener('keydown', key); document.removeEventListener('fullscreenchange', fsc);
    ov.classList.remove('on'); ov.innerHTML = '';
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    await api('/api/test', { name: 'screen', result: { shown: maxShown, total: colors.length } }).catch(() => {});
    toast('Тест екрана завершено. Позначте результат огляду.');
    refresh();
  };
  const next = () => { if (i < colors.length - 1) { i++; show(); } else end(); };
  const key = (e) => {
    e.preventDefault();
    if (e.key === 'Escape') end();
    else if (e.key === 'ArrowLeft') { i = Math.max(0, i - 1); show(); } else if ([' ', 'ArrowRight', 'Enter'].includes(e.key)) next();
  };
  const fsc = () => { if (!document.fullscreenElement && ov.classList.contains('on')) end(); };
  document.addEventListener('keydown', key);
  ov.onclick = next;
  if (ov.requestFullscreen) ov.requestFullscreen().then(() => document.addEventListener('fullscreenchange', fsc)).catch(() => {});
  show();
}

// --- Клавіатура
const K = (code, label, w, opt) => ({ code, label: label || code.replace(/^(Key|Digit)/, ''), w: w || 1, opt });
const KB_ROWS = [
  [K('Escape', 'Esc'), ...Array.from({ length: 12 }, (_, i) => K('F' + (i + 1))), K('Delete', 'Del')],
  [K('Backquote', '`'), ...'1234567890'.split('').map((d) => K('Digit' + d)), K('Minus', '-'), K('Equal', '='), K('Backspace', '⌫', 2)],
  [K('Tab', 'Tab', 1.5), ...'QWERTYUIOP'.split('').map((c) => K('Key' + c)), K('BracketLeft', '['), K('BracketRight', ']'), K('Backslash', '\\', 1.5)],
  [K('CapsLock', 'Caps', 1.8), ...'ASDFGHJKL'.split('').map((c) => K('Key' + c)), K('Semicolon', ';'), K('Quote', "'"), K('Enter', 'Enter', 2.2)],
  [K('ShiftLeft', 'Shift', 2.3), K('IntlBackslash', '\\', 1, true), ...'ZXCVBNM'.split('').map((c) => K('Key' + c)), K('Comma', ','), K('Period', '.'), K('Slash', '/'), K('ShiftRight', 'Shift', 2.7)],
  [K('ControlLeft', 'Ctrl', 1.4), K('MetaLeft', 'Win', 1.2), K('AltLeft', 'Alt', 1.2), K('Space', 'Пробіл', 6), K('AltRight', 'Alt', 1.2), K('ContextMenu', 'Menu', 1, true), K('ControlRight', 'Ctrl', 1.4), K('ArrowLeft', '←'), K('ArrowUp', '↑'), K('ArrowDown', '↓'), K('ArrowRight', '→')],
  [K('Insert', 'Ins', 1, true), K('Home', 'Home', 1, true), K('End', 'End', 1, true), K('PageUp', 'PgUp', 1, true), K('PageDown', 'PgDn', 1, true), K('PrintScreen', 'PrtSc', 1, true), K('NumLock', 'Num', 1, true),
    ...'7894561230'.split('').map((d) => K('Numpad' + d, 'N' + d, 1, true)), K('NumpadDecimal', 'N.', 1, true), K('NumpadAdd', 'N+', 1, true), K('NumpadSubtract', 'N−', 1, true), K('NumpadMultiply', 'N*', 1, true), K('NumpadDivide', 'N/', 1, true), K('NumpadEnter', 'N⏎', 1, true)],
];
const KB = { pressed: new Set(), down: new Set(), other: new Set(), active: false, dirty: false };

TABS.keyboard = {
  shell: () => `<h2>Тест клавіатури</h2>
    <p>Натисніть «Почати», потім по черзі натисніть кожну клавішу. Зареєстровані клавіші стануть зеленими, затиснуті — синіми (якщо клавіша залишається синьою після відпускання — вона залипає).</p>
    <p class="small muted">Пунктиром позначено клавіші, яких може не бути на цій моделі. Клавіша Fn обробляється самим ноутбуком і тут не відображається. Якщо F1–F12 керують гучністю/яскравістю, натискайте їх разом з Fn. Win відкриває меню «Пуск» — закрийте його й продовжуйте.</p>
    <div class="row" style="margin-bottom:12px"><button class="btn primary" id="kbStart">Почати тест</button><button class="btn" id="kbSave">Зберегти результат</button><button class="btn" id="kbReset">Скинути</button><span id="kbCount" class="badge"></span></div>
    <div class="kb-wrap" id="kbWrap" tabindex="0"><div class="kb">${KB_ROWS.map((r) => `<div class="r">${r.map((k) => `<div class="k ${k.opt ? 'opt' : ''}" data-code="${k.code}" style="flex-grow:${k.w}">${esc(k.label)}</div>`).join('')}</div>`).join('')}</div></div>
    <p class="small muted" id="kbOther" style="margin-top:8px"></p>`,
  mount() {
    this.paint();
    $('#kbStart').onclick = () => { KB.active = true; $('#kbWrap').classList.add('active'); $('#kbWrap').focus(); $('#kbStart').textContent = 'Тест триває…'; };
    $('#kbReset').onclick = () => { KB.pressed.clear(); KB.other.clear(); KB.dirty = true; this.paint(); };
    $('#kbSave').onclick = () => this.save(true);
    this.kd = (e) => {
      if (!KB.active) return;
      e.preventDefault();
      KB.down.add(e.code); KB.dirty = true;
      if (!$(`[data-code="${e.code}"]`)) KB.other.add(e.code || e.key);
      KB.pressed.add(e.code);
      this.paint();
    };
    this.ku = (e) => {
      if (!KB.active) return;
      e.preventDefault();
      KB.down.delete(e.code); KB.pressed.add(e.code); // PrintScreen надходить лише як keyup
      this.paint();
    };
    this.blur = () => { KB.down.clear(); this.paint(); };
    document.addEventListener('keydown', this.kd, true);
    document.addEventListener('keyup', this.ku, true);
    window.addEventListener('blur', this.blur);
  },
  unmount() {
    document.removeEventListener('keydown', this.kd, true);
    document.removeEventListener('keyup', this.ku, true);
    window.removeEventListener('blur', this.blur);
    if (KB.dirty) this.save(false);
    KB.active = false;
  },
  paint() {
    const req = KB_ROWS.flat().filter((k) => !k.opt);
    $$('#kbWrap .k').forEach((el) => { el.classList.toggle('done', KB.pressed.has(el.dataset.code)); el.classList.toggle('down', KB.down.has(el.dataset.code)); });
    const done = req.filter((k) => KB.pressed.has(k.code)).length;
    $('#kbCount').textContent = `Основні клавіші: ${done} з ${req.length}`;
    $('#kbOther').textContent = KB.other.size ? 'Інші натиснуті клавіші: ' + Array.from(KB.other).join(', ') : '';
  },
  async save(manual) {
    const req = KB_ROWS.flat().filter((k) => !k.opt);
    const missing = req.filter((k) => !KB.pressed.has(k.code)).map((k) => k.label);
    await api('/api/test', { name: 'keyboard', result: { pressed: req.length - missing.length, total: req.length, missing, optionalPressed: KB_ROWS.flat().filter((k) => k.opt && KB.pressed.has(k.code)).length, other: Array.from(KB.other) } }).catch(() => {});
    KB.dirty = false;
    if (manual) { toast('Результат тесту клавіатури збережено.'); refresh(); }
  },
};

// --- Тачпад
const TP = { cells: new Set(), left: 0, right: 0, middle: 0, dbl: 0, scroll: 0, hscroll: 0, pinch: 0, dirty: false };
const TP_COLS = 16, TP_ROWS = 8;
TABS.touchpad = {
  shell: () => `<h2>Тест тачпада</h2>
    <p>Проведіть пальцем по всій області нижче — зафарбовані клітинки показують, де курсор рухався. Перевірте кліки (ліва, права кнопки, «тап»), прокрутку двома пальцями та масштабування щипком.</p>
    <canvas class="pad" id="pad"></canvas>
    <div class="row" style="margin-top:10px" id="tpStats"></div>
    <div class="row" style="margin-top:10px"><button class="btn" id="tpSave">Зберегти результат</button><button class="btn" id="tpReset">Скинути</button></div>`,
  mount() {
    const c = $('#pad');
    const ctx = c.getContext('2d');
    const resize = () => { c.width = c.clientWidth; c.height = c.clientHeight; this.draw(); };
    this.draw = () => {
      ctx.clearRect(0, 0, c.width, c.height);
      const cw = c.width / TP_COLS, ch = c.height / TP_ROWS;
      ctx.fillStyle = '#cdebd9';
      for (const k of TP.cells) { const [x, y] = k.split(':').map(Number); ctx.fillRect(x * cw, y * ch, cw, ch); }
      ctx.strokeStyle = '#e3e6ea';
      for (let i = 1; i < TP_COLS; i++) { ctx.beginPath(); ctx.moveTo(i * cw, 0); ctx.lineTo(i * cw, c.height); ctx.stroke(); }
      for (let i = 1; i < TP_ROWS; i++) { ctx.beginPath(); ctx.moveTo(0, i * ch); ctx.lineTo(c.width, i * ch); ctx.stroke(); }
      const cov = Math.round(100 * TP.cells.size / (TP_COLS * TP_ROWS));
      $('#tpStats').innerHTML = [`Покрито: ${cov}%`, `Лівий клік: ${TP.left}`, `Правий клік: ${TP.right}`, `Середній: ${TP.middle}`, `Подвійний: ${TP.dbl}`, `Прокрутка: ${TP.scroll}`, `Гориз. прокрутка: ${TP.hscroll}`, `Масштаб (щипок): ${TP.pinch}`].map((t) => `<span class="badge">${t}</span>`).join('');
    };
    c.addEventListener('pointermove', (e) => {
      const r = c.getBoundingClientRect();
      const x = Math.floor((e.clientX - r.left) / r.width * TP_COLS), y = Math.floor((e.clientY - r.top) / r.height * TP_ROWS);
      const k = `${Math.min(TP_COLS - 1, Math.max(0, x))}:${Math.min(TP_ROWS - 1, Math.max(0, y))}`;
      if (!TP.cells.has(k)) { TP.cells.add(k); TP.dirty = true; this.draw(); }
    });
    c.addEventListener('mousedown', (e) => { e.preventDefault(); if (e.button === 0) TP.left++; else if (e.button === 2) TP.right++; else if (e.button === 1) TP.middle++; TP.dirty = true; this.draw(); });
    c.addEventListener('dblclick', () => { TP.dbl++; this.draw(); });
    c.addEventListener('contextmenu', (e) => e.preventDefault());
    c.addEventListener('wheel', (e) => { e.preventDefault(); if (e.ctrlKey) TP.pinch++; else if (Math.abs(e.deltaX) > Math.abs(e.deltaY)) TP.hscroll++; else TP.scroll++; TP.dirty = true; this.draw(); }, { passive: false });
    $('#tpSave').onclick = () => this.save(true);
    $('#tpReset').onclick = () => { Object.assign(TP, { left: 0, right: 0, middle: 0, dbl: 0, scroll: 0, hscroll: 0, pinch: 0 }); TP.cells.clear(); this.draw(); };
    this.onResize = resize; window.addEventListener('resize', resize); resize();
  },
  unmount() { window.removeEventListener('resize', this.onResize); if (TP.dirty) this.save(false); },
  async save(manual) {
    const coverage = Math.round(100 * TP.cells.size / (TP_COLS * TP_ROWS));
    await api('/api/test', { name: 'touchpad', result: { coverage, left: TP.left, right: TP.right, middle: TP.middle, dbl: TP.dbl, scroll: TP.scroll, hscroll: TP.hscroll, pinch: TP.pinch } }).catch(() => {});
    TP.dirty = false;
    if (manual) { toast('Результат тесту тачпада збережено.'); refresh(); }
  },
};

// --- Камера
TABS.camera = {
  shell: () => `<h2>Вебкамера</h2><p>Натисніть «Увімкнути камеру» — браузер запитає дозвіл. Перевірте чіткість, кольори, відсутність смуг і плям. Індикатор біля камери має світитися.</p>
    <div class="grid2"><div><video class="cam" id="cam" autoplay playsinline muted></video></div><div id="camInfo"></div></div>
    <div class="row" style="margin-top:10px"><button class="btn primary" id="camOn">Увімкнути камеру</button><button class="btn" id="camOff">Вимкнути</button></div>`,
  mount() {
    $('#camOn').onclick = async () => {
      try {
        this.stream = await navigator.mediaDevices.getUserMedia({ video: { width: { ideal: 1920 }, height: { ideal: 1080 } } });
        const v = $('#cam'); v.srcObject = this.stream;
        v.onloadedmetadata = () => {
          const tr = this.stream.getVideoTracks()[0];
          $('#camInfo').innerHTML = kv([['Камера', esc(tr.label)], ['Роздільна здатність', `${v.videoWidth}×${v.videoHeight}`]]);
          api('/api/test', { name: 'camera', result: { label: tr.label, width: v.videoWidth, height: v.videoHeight } }).catch(() => {});
        };
      } catch (e) { $('#camInfo').innerHTML = `<div class="notice warn">Камера недоступна: ${esc(e.message || e.name)}. Перевірте фізичну шторку, клавішу вимкнення камери та дозволи Windows.</div>`; }
    };
    $('#camOff').onclick = () => this.stop();
    this.update();
  },
  update() {
    const d = data('peripherals');
    if (d && !this.stream) set('camInfo', `<p class="muted small">Windows бачить: ${arr(d.camera).map((c) => esc(c.name)).join(', ') || 'камеру не виявлено'}</p>`);
  },
  stop() { if (this.stream) { this.stream.getTracks().forEach((t) => t.stop()); this.stream = null; } },
  unmount() { this.stop(); },
};

// --- Мікрофон
TABS.mic = {
  shell: () => `<h2>Мікрофон</h2><p>Увімкніть мікрофон і скажіть кілька слів — індикатор рівня має реагувати. Потім зробіть 5-секундний запис і прослухайте його.</p>
    <div class="meter"><div id="micLvl"></div></div>
    <div class="row" style="margin-top:12px"><button class="btn primary" id="micOn">Увімкнути мікрофон</button><button class="btn" id="micRec" disabled>Записати 5 с</button><button class="btn" id="micOff">Вимкнути</button></div>
    <div id="micOut" style="margin-top:12px"></div>`,
  mount() {
    $('#micOn').onclick = async () => {
      try {
        this.stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false } });
        this.ac = new AudioContext();
        const an = this.ac.createAnalyser(); an.fftSize = 1024;
        this.ac.createMediaStreamSource(this.stream).connect(an);
        const buf = new Float32Array(an.fftSize);
        let peak = 0;
        const tick = () => {
          if (!this.stream) return;
          an.getFloatTimeDomainData(buf);
          let m = 0; for (const v of buf) m = Math.max(m, Math.abs(v));
          peak = Math.max(peak * 0.92, m);
          $('#micLvl').style.width = Math.min(100, peak * 140) + '%';
          this.raf = requestAnimationFrame(tick);
        };
        tick();
        $('#micRec').disabled = false;
        $('#micOut').innerHTML = `<p class="small muted">Мікрофон: ${esc(this.stream.getAudioTracks()[0].label)}</p>`;
      } catch (e) { $('#micOut').innerHTML = `<div class="notice warn">Мікрофон недоступний: ${esc(e.message || e.name)}</div>`; }
    };
    $('#micRec').onclick = () => {
      const rec = new MediaRecorder(this.stream); const chunks = [];
      rec.ondataavailable = (e) => chunks.push(e.data);
      rec.onstop = () => {
        const url = URL.createObjectURL(new Blob(chunks, { type: rec.mimeType }));
        $('#micOut').innerHTML = `<p>Прослухайте запис:</p><audio controls src="${url}"></audio>`;
        api('/api/test', { name: 'mic', result: { recorded: true } }).catch(() => {});
      };
      rec.start(); $('#micRec').disabled = true; $('#micRec').textContent = 'Запис…';
      setTimeout(() => { rec.stop(); $('#micRec').disabled = false; $('#micRec').textContent = 'Записати 5 с'; }, 5000);
    };
    $('#micOff').onclick = () => this.stop();
  },
  stop() {
    cancelAnimationFrame(this.raf);
    if (this.stream) { this.stream.getTracks().forEach((t) => t.stop()); this.stream = null; }
    if (this.ac) { this.ac.close(); this.ac = null; }
    const l = $('#micLvl'); if (l) l.style.width = '0';
  },
  unmount() { this.stop(); },
};

// --- Динаміки
TABS.speakers = {
  shell: () => `<h2>Динаміки та роз'єм для навушників</h2><p>Встановіть гучність Windows на 50–70%. Перевірте кожен канал окремо, а розгорткою частот — чи немає хрипу або деренчання корпусу. Потім підключіть навушники й повторіть перевірку каналів; похитайте штекер — звук не повинен тріщати чи пропадати.</p>
    <div class="row"><button class="btn" data-tone="-1">Лівий канал</button><button class="btn" data-tone="1">Правий канал</button><button class="btn" data-tone="0">Обидва канали</button><button class="btn" id="sweep">Розгортка 80 Гц → 12 кГц</button></div>`,
  mount() {
    const play = (pan, f0, f1, dur) => {
      const ac = new AudioContext();
      const o = ac.createOscillator(), g = ac.createGain(), p = ac.createStereoPanner();
      o.frequency.setValueAtTime(f0, ac.currentTime);
      if (f1) o.frequency.exponentialRampToValueAtTime(f1, ac.currentTime + dur);
      g.gain.setValueAtTime(0, ac.currentTime); g.gain.linearRampToValueAtTime(0.25, ac.currentTime + 0.05); g.gain.setValueAtTime(0.25, ac.currentTime + dur - 0.1); g.gain.linearRampToValueAtTime(0, ac.currentTime + dur);
      p.pan.value = pan;
      o.connect(g).connect(p).connect(ac.destination);
      o.start(); o.stop(ac.currentTime + dur);
      o.onended = () => ac.close();
      api('/api/test', { name: 'speakers', result: { played: true } }).catch(() => {});
    };
    $$('[data-tone]').forEach((b) => { b.onclick = () => play(+b.dataset.tone, 440, 0, 1.5); });
    $('#sweep').onclick = () => play(0, 80, 12000, 8);
  },
};

// --- Wi-Fi
TABS.wifi = {
  shell: () => `<h2>Wi-Fi</h2><p>Програма перевіряє наявність адаптера і видимі мережі. Підключення до мережі — лише за згодою власника ноутбука і вручну через Windows.</p><div id="wifi"></div>`,
  update() {
    const d = data('peripherals');
    if (!d) { set('wifi', placeholder('peripherals', 'периферія')); return; }
    const ad = arr(d.wifiAdapters);
    set('wifi', kv([
      ['Адаптер', ad.map((a) => `${esc(a.description)} <span class="muted">(${esc(a.status)}${a.linkSpeed ? ', ' + esc(a.linkSpeed) : ''})</span>`).join('<br>') || '<b>не виявлено</b>'],
      ['Видимих мереж', n0(d.wifiNetworkCount)],
      ['Мережі', arr(d.wifiNetworks).map(esc).join(', ')],
    ]) + (d.wifiMessage ? `<p class="small muted">Відповідь Windows: ${esc(d.wifiMessage)}</p><p class="small muted">У Windows 11 перелік мереж може бути прихований, якщо вимкнено доступ до розташування. Відкрийте список мереж Wi-Fi у треї — там мережі видно завжди.</p>` : '') + `<div style="margin-top:10px">${refreshBtn('peripherals')}</div>`);
  },
};

// --- Мережа (Ethernet, якість Wi-Fi, швидкість інтернету)
TABS.network = {
  shell: () => `<h2>Мережа</h2>
    <p>Мережеві адаптери, стан з'єднання та сила сигналу Wi-Fi. Слабкий сигнал поблизу роутера може свідчити про пошкоджені антени (їх часто відривають при розбиранні дисплея).</p>
    <div id="net"></div>
    <h3 style="margin-top:18px">Тест швидкості інтернету (необов'язково)</h3>
    <p class="small">Використовується загальнодоступний сервіс speed.cloudflare.com: передаються лише випадкові дані для вимірювання швидкості, жодної інформації про ноутбук. Потрібне підключення до інтернету (за згодою власника). Порівняйте результат з іншим пристроєм у тій самій мережі.</p>
    <div class="row"><button class="btn" id="netStart">Перевірити швидкість</button><span id="netRes"></span></div>`,
  mount() {
    $('#netStart').onclick = async () => {
      const ok = await confirmModal('Перевірити швидкість інтернету?', '<p>Програма звернеться до speed.cloudflare.com і завантажить/вивантажить до ~150 МБ випадкових даних (≈20 секунд). Дані про ноутбук не передаються.</p>', 'Перевірити');
      if (!ok) return;
      try { await api('/api/net/start', {}); } catch (e) { toast(e.message); return; }
      loop();
    };
    this.update();
  },
  update() {
    const d = data('network');
    if (!d) set('net', placeholder('network', 'мережеві адаптери'));
    else {
      const kinds = { wifi: 'Wi-Fi', ethernet: 'Ethernet', bluetooth: 'Bluetooth', other: 'інше' };
      const w = d.wifi || {};
      set('net', `<table class="list"><tr><th>Тип</th><th>Адаптер</th><th>Стан</th><th>Швидкість</th></tr>${arr(d.adapters).map((a) => `<tr><td>${kinds[a.kind] || esc(a.kind)}${a.usb ? ' (USB)' : ''}</td><td>${esc(a.description)}</td><td>${a.status === 'Up' ? '<span class="badge ok">підключено</span>' : esc(a.status)}</td><td>${esc(a.status === 'Up' ? a.linkSpeed : '')}</td></tr>`).join('')}</table>
        ${w.connected ? `<p style="margin-top:10px">Wi-Fi: сигнал <b>${n0(w.signalPct)}%</b>${w.radio ? ', ' + esc(w.radio) : ''}${w.rxMbps ? `, швидкість каналу ${n0(w.rxMbps)}/${n0(w.txMbps)} Мбіт/с` : ''}</p>` : '<p class="muted small" style="margin-top:10px">Wi-Fi не підключено до мережі.</p>'}
        <p class="small muted">Ethernet: під'єднайте кабель і натисніть «Оновити» — стан має змінитися на «підключено» зі швидкістю 1 Гбіт/с або вище.</p><div>${refreshBtn('network')}</div>`);
    }
    const ns = (S.running && S.running.net) || {};
    const t = test('net');
    $('#netStart').disabled = !!ns.running;
    set('netRes', ns.running ? `<span class="badge info"><span class="spin"></span> Вимірювання: ${esc(ns.stage)}…</span>`
      : t ? (t.ok ? `<span class="badge ok">↓ ${t.downMbps} Мбіт/с · ↑ ${t.upMbps} Мбіт/с · затримка ${t.latencyMs} мс</span>` : `<span class="badge warn">${esc(t.error || 'помилка')}</span>`) : '');
  },
};

// --- Bluetooth
TABS.bluetooth = {
  shell: () => `<h2>Bluetooth</h2><div id="bt"></div>
    <p style="margin-top:12px">Пошук пристроїв: увімкніть поруч телефон або навушники з видимим Bluetooth і натисніть кнопку. Браузер покаже список знайдених пристроїв — вибір пристрою підтверджує, що адаптер працює (з'єднання не встановлюється).</p>
    <button class="btn primary" id="btScan">Знайти пристрої поруч</button> <span id="btRes"></span>`,
  mount() {
    $('#btScan').onclick = async () => {
      if (!navigator.bluetooth) { $('#btRes').textContent = 'Пошук у браузері недоступний. Перевірте вручну: Параметри → Bluetooth → Додати пристрій.'; return; }
      try {
        const dev = await navigator.bluetooth.requestDevice({ acceptAllDevices: true });
        $('#btRes').innerHTML = `<span class="badge ok">Знайдено: ${esc(dev.name || dev.id)}</span>`;
        await api('/api/test', { name: 'bluetoothScan', result: { device: dev.name || 'пристрій без назви' } });
        refresh();
      } catch (e) { $('#btRes').textContent = e.name === 'NotFoundError' ? 'Пошук скасовано або пристроїв не знайдено.' : 'Помилка: ' + (e.message || e.name); }
    };
  },
  update() {
    const d = data('peripherals');
    if (!d) { set('bt', placeholder('peripherals', 'периферія')); return; }
    set('bt', kv([['Адаптер', arr(d.bluetooth).map((b) => `${esc(b.name)} <span class="muted">(${esc(b.status)})</span>`).join('<br>') || 'не виявлено'], ['Служба Bluetooth', esc(d.bluetoothService)]]));
  },
};

// --- Порти (USB, відеовиходи) — живий моніторинг
const PORTS = { timer: null, base: null, last: null, seen: {} };
async function pollPorts() {
  try {
    const r = await api('/api/ports');
    if (r.error) return;
    PORTS.last = r;
    if (!PORTS.base) PORTS.base = new Set(arr(r.usb).map((u) => u.id));
    for (const u of arr(r.usb)) if (!PORTS.base.has(u.id) && !PORTS.seen[u.id]) PORTS.seen[u.id] = new Date().toLocaleTimeString('uk-UA');
    document.dispatchEvent(new CustomEvent('ports'));
  } catch (e) { /* ігноруємо */ }
}
function portsUse(on) {
  if (on && !PORTS.timer) { pollPorts(); PORTS.timer = setInterval(pollPorts, 3000); }
  if (!on && PORTS.timer) { clearInterval(PORTS.timer); PORTS.timer = null; }
}

TABS.usb = {
  shell: () => `<h2>USB-порти</h2>
    <p>Вставте тестову флешку або мишу <b>по черзі в кожен USB-порт</b> (USB-A і USB-C). Новий пристрій має з'явитися в списку протягом кількох секунд. Порт, після вставлення в який нічого не з'являється, — несправний.</p>
    <div class="row" style="margin-bottom:10px"><span class="badge info"><span class="spin"></span> Стеження за портами увімкнено</span><button class="btn" id="usbBase">Скинути список нових</button></div>
    <div class="grid2"><div><h3>Нові підключення</h3><div id="usbNew" class="tile-list"></div></div><div><h3>Знімні диски</h3><div id="usbDisks" class="tile-list"></div></div></div>
    <details style="margin-top:12px"><summary>Усі USB-пристрої</summary><div id="usbAll" class="tile-list" style="margin-top:8px"></div></details>`,
  mount() {
    portsUse(true);
    this.on = () => this.paint(); document.addEventListener('ports', this.on);
    $('#usbBase').onclick = () => { PORTS.base = null; PORTS.seen = {}; pollPorts(); };
    this.paint();
  },
  unmount() { portsUse(false); document.removeEventListener('ports', this.on); },
  paint() {
    const r = PORTS.last;
    if (!r) { set('usbNew', '<p class="muted">Опитування портів…</p>'); return; }
    const usb = arr(r.usb);
    const nw = usb.filter((u) => PORTS.seen[u.id]);
    set('usbNew', nw.length ? nw.map((u) => `<div class="tile new"><span class="grow">${esc(u.name)}</span><span class="small muted">${PORTS.seen[u.id]}</span></div>`).join('') : '<p class="muted">Поки нічого нового. Вставте пристрій у порт.</p>');
    set('usbDisks', arr(r.removable).map((d) => `<div class="tile"><b>${esc(d.drive)}</b><span class="grow">${esc(d.label || '')}</span><span class="small muted">${d.size ? dgb(d.size) : ''}</span></div>`).join('') || '<p class="muted">Немає</p>');
    set('usbAll', usb.map((u) => `<div class="tile ${PORTS.seen[u.id] ? 'new' : ''}"><span class="grow">${esc(u.name)}</span><span class="small muted">${esc(u.cls || '')}</span></div>`).join(''));
  },
};

TABS.video = {
  shell: () => `<h2>HDMI / USB-C (відеовихід)</h2>
    <p>Підключіть зовнішній монітор або телевізор до HDMI, а потім (якщо є) через USB-C / Thunderbolt. Зовнішній дисплей має з'явитися в списку, а на ньому — зображення.</p>
    <p class="small muted">Для перевірки USB-C потрібен кабель або адаптер з підтримкою DisplayPort Alt Mode; не всі порти USB-C ноутбука виводять відео.</p>
    <div id="vid" class="tile-list"></div>`,
  mount() { portsUse(true); this.on = () => this.paint(); document.addEventListener('ports', this.on); this.paint(); },
  unmount() { portsUse(false); document.removeEventListener('ports', this.on); },
  paint() {
    const r = PORTS.last;
    if (!r) { set('vid', '<p class="muted">Опитування…</p>'); return; }
    set('vid', arr(r.monitors).map((m) => {
      const ext = ![2147483648, 11, 6].includes(m.output);
      return `<div class="tile ${ext ? 'new' : ''}"><span class="grow">${esc([m.maker, m.name].filter(Boolean).join(' ') || 'Дисплей')}</span><span class="badge">${outName(m.output)}</span>${m.active ? '<span class="badge ok">активний</span>' : ''}</div>`;
    }).join('') || '<p class="muted">Дисплеї не знайдено.</p>');
  },
};

TABS.power = {
  shell: () => `<h2>Роз'єм живлення та заряджання</h2>
    <p>Підключіть адаптер. Обережно похитайте штекер у роз'ємі та сам кабель біля штекера. Якщо живлення «пропадає» — лічильник розривів збільшиться, а статус коротко зміниться на «від батареї».</p>
    <div class="grid2"><div id="pw"></div><div><canvas class="chart" id="pwChart" style="height:140px"></canvas>${legend([['#1f7a4d', 'потужність заряду, Вт']])}</div></div>`,
  mount() {
    sensorsUse('power', true);
    this.base = S.session.sensors.powerTransitions;
    this.on = () => this.paint(); document.addEventListener('sensors', this.on); this.paint();
  },
  unmount() { sensorsUse('power', false); document.removeEventListener('sensors', this.on); },
  paint() {
    const s = lastSample();
    if (!s || !s.bat) { set('pw', '<p class="muted">Очікуємо дані про живлення…</p>'); return; }
    const b = s.bat;
    set('pw', kv([
      ['Адаптер', b.online ? '<span class="badge ok">підключено</span>' : '<span class="badge warn">від батареї</span>'],
      ['Заряджання', b.charging ? 'так' + (b.chargeRate ? `, ${(b.chargeRate / 1000).toFixed(1)} Вт` : '') : 'ні'],
      ['Рівень заряду', has(s.batPct) ? s.batPct + '%' : ''],
      ['Розривів живлення за сесію', n0(S.session.sensors.powerTransitions)],
    ]));
    drawChart($('#pwChart'), [{ data: SENS.samples.slice(-120).map((x) => (x.bat && x.bat.charging ? (x.bat.chargeRate || 0) / 1000 : 0)), color: '#1f7a4d', min: 0 }]);
  },
};

// ------------------------------------------------------------------ Безпека
VIEWS.security = {
  shell: () => `<div id="sec-admin"></div>
    <div class="grid2"><div class="card"><div class="section-title"><h2 style="flex:1;margin:0">Ідентифікація</h2><span id="sec-btn"></span></div><div id="sec-ids"></div></div>
      <div class="card"><h2>Перевірка через офіційне джерело</h2><div id="sec-off"></div></div></div>
    <div class="card"><h2>Захист і керування пристроєм</h2><div id="sec-mgmt"></div></div>
    <div class="card"><h2>Історія перевірок цього ноутбука</h2><div id="sec-hist"></div></div>
    <div class="card"><h2>Висновки</h2><div id="fx"></div></div>
    <div class="card"><h2>Ваша перевірка документів</h2>${manualHTML(['security.label', 'security.docs'])}</div>
    <div class="notice info"><b>Важливо.</b> Збіг серійних номерів, відсутність блокувань або чинна гарантія не є доказом законного походження пристрою. Попросіть документ або чек із серійним номером і перевірте відповідність. За наявності підозр зверніться до відповідних офіційних органів.</div>`,
  update() {
    set('sec-admin', adminNotice('детальний стан TPM, Secure Boot і BitLocker'));
    const d = data('security');
    set('sec-btn', d ? refreshBtn('security') : '');
    if (!d) { set('sec-ids', placeholder('security', 'ідентифікаційні дані')); set('sec-off', ''); set('sec-mgmt', ''); set('fx', ''); return; }
    const i = d.ids || {};
    set('sec-ids', kv([
      ['Виробник', esc(i.manufacturer)], ['Модель', esc(i.model)], ['SKU', esc(i.sku)],
      ['Серійний номер (BIOS)', esc(i.biosSerial)], ['Серійний номер (SMBIOS)', esc(i.productSerial)], ['Серійний номер (корпус)', esc(i.enclosureSerial)],
      ['Серійний номер плати', esc(i.boardSerial)], ['UUID', `<span class="small">${esc(i.uuid)}</span>`], ['Asset tag', i.assetTag && !/no asset/i.test(i.assetTag) ? esc(i.assetTag) : ''],
    ]));
    const w = S.warranty;
    set('sec-off', `<p>Звірте серійний номер на офіційному сайті виробника — не використовуйте невідомі сторонні сервіси.</p>
      ${kv([['Серійний номер', S.serial ? `<b>${esc(S.serial)}</b> <button class="btn" id="copySerial" style="padding:2px 10px">Копіювати</button>` : 'не визначено'], ['Виробник', esc(w.manufacturer)]])}
      ${w.url ? `<p style="margin-top:10px"><a class="btn primary" href="${esc(w.url)}" target="_blank" rel="noopener">Відкрити офіційну сторінку ${esc(w.name)}</a></p><p class="small muted">${esc(w.url)}</p>`
        : '<p class="muted" style="margin-top:10px">Для цього виробника офіційну сторінку не визначено автоматично. Знайдіть розділ «Warranty check» / «Перевірка гарантії» на офіційному сайті виробника.</p>'}
      <p class="small muted">Потрібне підключення до інтернету. Порівняйте модель і дату продажу з тим, що каже продавець.</p>`);
    const cp = $('#copySerial'); if (cp) cp.onclick = () => navigator.clipboard.writeText(S.serial).then(() => toast('Серійний номер скопійовано.'));
    const pw = { 0: 'не встановлено', 1: '<b>встановлено</b>', 2: 'не підтримується', 3: 'невідомо' };
    const m = d.management || {}, t = d.tpm || {}, sb = d.secureBoot || {}, lic = d.license || {};
    const tpmTxt = t.present ? `є${t.specVersion ? ', версія ' + esc(t.specVersion.split(',')[0]) : ''}${t.enabled ? ', увімкнено' : ', вимкнено'}` : arr(t.devices).length ? esc(arr(t.devices)[0].name) : 'не виявлено';
    const sbTxt = sb.confirm === true || sb.registry === 1 ? 'увімкнено' : sb.confirm === false || sb.registry === 0 ? 'вимкнено' : 'невідомо';
    set('sec-mgmt', `<div class="grid2"><div>${kv([
      ['TPM', tpmTxt], ['Secure Boot', sbTxt + (sb.firmwareType ? ` <span class="muted">(${esc(sb.firmwareType)})</span>` : '')],
      ['Пароль адміністратора BIOS', pw[d.passwords && d.passwords.admin] || '—'], ['Пароль увімкнення', pw[d.passwords && d.passwords.powerOn] || '—'],
      ['Активація Windows', lic.status === 1 ? 'активовано' + (lic.channel ? ` (${esc(lic.channel)})` : '') : has(lic.status) ? 'не активовано' : '—'],
    ])}</div><div>${kv([
      ['Домен / робоча група', esc(m.partOfDomain ? 'домен ' + m.domain : m.workgroup || m.domain)],
      ['Microsoft Entra ID (Azure AD)', esc(m.AzureAdJoined || '—') + (m.TenantName ? ` · ${esc(m.TenantName)}` : '')],
      ['MDM-керування', arr(m.enrollments).filter((e) => e.provider).map((e) => esc(e.provider + (e.upnDomain ? ' ' + e.upnDomain : ''))).join('<br>') || 'немає'],
      ['Windows Autopilot', m.autopilot && m.autopilot.tenantDomain ? `<b>${esc(m.autopilot.tenantDomain)}</b>` : 'не виявлено'],
      ['Агенти / віддалений доступ', arr(d.services).map((s) => esc(s.display || s.name)).join('<br>') || 'не виявлено'],
    ])}</div></div>`);
    const hist = arr(S.history);
    set('sec-hist', hist.length ? `<p class="small">На цій флешці збережено попередні перевірки з тим самим серійним номером. Програма порівнює лічильники: якщо напрацювання диска чи цикли батареї зменшилися — компоненти замінили або лічильники «скрутили».</p>
      <table class="list"><tr><th>Дата</th><th>Напрацювання дисків</th><th>Записано</th><th>Цикли батареї</th><th>Пам'ять</th><th>Крит./попер.</th></tr>${hist.map((h) => `<tr><td>${esc(new Date(h.date).toLocaleString('uk-UA'))}</td><td>${arr(h.disks).map((d) => n0(d.powerOnHours) + ' год').join(', ') || '—'}</td><td>${arr(h.disks).map((d) => (d.written ? tbw(d.written) : '—')).join(', ') || '—'}</td><td>${n0(h.batteryCycles) }</td><td>${h.ramBytes ? gb(h.ramBytes) : '—'}</td><td>${h.crit} / ${h.warn}</td></tr>`).join('')}</table>`
      : '<p class="muted small">Попередніх перевірок цього ноутбука на флешці не знайдено. Якщо перевіряти ноутбук повторно (наприклад, перед купівлею і через кілька днів), програма автоматично порівняє результати.</p>');
    set('fx', findingsHTML(['security', 'history'], { source: 'auto' }));
  },
};

// ------------------------------------------------------------------ Windows і програми
VIEWS.windows = {
  shell: () => `<div id="win-admin"></div>
    <div class="grid2"><div class="card"><div class="section-title"><h2 style="flex:1;margin:0">Стан Windows</h2><span id="win-btn"></span></div><div id="win-main"></div></div>
      <div class="card"><h2>Антивірус і загрози</h2><div id="win-av"></div></div></div>
    <div class="card"><h2>Висновки</h2><div id="fx"></div></div>
    <div class="card"><h2>Програми й автозапуск</h2><div id="win-sw"></div></div>
    <div class="notice info small">Програма лише читає списки встановлених програм, процесів і автозапуску. Нічого не сканується, не видаляється й не змінюється. Після покупки ноутбука з рук рекомендовано чисте встановлення Windows з офіційного образу.</div>`,
  update() {
    set('win-admin', adminNotice('перевірка цілісності образу Windows (DISM)'));
    const d = data('winhealth');
    set('win-btn', d ? refreshBtn('winhealth') : '');
    if (!d) { set('win-main', placeholder('winhealth', 'стан Windows і програм')); set('win-av', ''); set('win-sw', ''); set('fx', findingsHTML(['windows'])); return; }
    const ih = { healthy: '<span class="badge ok">без пошкоджень</span>', repairable: '<span class="badge warn">є пошкодження (можна відновити)</span>', nonrepairable: '<span class="badge crit">пошкоджено</span>' }[(d.imageHealth || '').toLowerCase()];
    const prof = arr(d.profiles);
    set('win-main', kv([
      ['Цілісність образу (DISM)', ih || (d.isAdmin ? esc(d.imageHealthError || 'невідомо') : 'потрібні права адміністратора')],
      ['Встановлено', esc((d.osInstall || '').split('T')[0])],
      ['Оновлення', d.lastHotfix ? `останнє ${esc(d.lastHotfix.split('T')[0])} (${esc(d.lastHotfixId || '')}), усього ${n0(d.hotfixCount)}` : '—'],
      ['Служба Windows Update', d.updateService ? esc(d.updateService.status + ', ' + d.updateService.startType) : ''],
      ['Профілі користувачів', `${prof.length}: ${prof.map((p) => esc((p.path || '').split('\\').pop())).join(', ')}`],
      ['Ознаки неофіційної активації', d.kmsHost || arr(d.activatorFiles).length ? `<b>${esc([d.kmsHost ? 'KMS: ' + d.kmsHost : '', ...arr(d.activatorFiles)].filter(Boolean).join(', '))}</b>` : 'не виявлено'],
    ]));
    const df = d.defender || {};
    const th = arr(d.threats);
    set('win-av', kv([
      ['Антивірусні продукти', arr(d.avProducts).map((a) => esc(a.name)).join(', ') || '—'],
      ['Microsoft Defender', d.defender ? `${df.realtime ? 'захист у реальному часі увімкнено' : '<b>захист у реальному часі вимкнено</b>'}${df.signatures ? `, бази від ${esc(df.signatures.split('T')[0])}` : ''}` : esc(d.defenderError || '—')],
      ['Виявлені загрози (історія)', th.length ? th.slice(0, 8).map((t) => `${esc(t.name)} <span class="muted small">${esc((t.time || '').split('T')[0])}${t.success ? ', знешкоджено' : ', <b>не знешкоджено</b>'}</span>`).join('<br>') : 'немає'],
    ]));
    const sw = arr(d.software);
    set('win-sw', `<details><summary>Встановлені програми (${sw.length})</summary><table class="list">${sw.map((x) => `<tr><td>${esc(x.name)}</td><td class="muted small">${esc(x.publisher || '')}</td></tr>`).join('')}</table></details>
      <details><summary>Автозапуск (${arr(d.autorun).length})</summary><table class="list">${arr(d.autorun).map((x) => `<tr><td>${esc(x.name)}</td><td class="small" style="word-break:break-all">${esc(x.cmd)}</td></tr>`).join('')}</table></details>
      <details><summary>Сторонні заплановані завдання (${arr(d.tasks).length})</summary><table class="list">${arr(d.tasks).map((x) => `<tr><td>${esc(x.name)}</td><td class="small" style="word-break:break-all">${esc(x.exec)}</td></tr>`).join('')}</table></details>`);
    set('fx', findingsHTML(['windows'], { emptyText: 'Зауважень немає.' }));
  },
};

// ------------------------------------------------------------------ Температури
VIEWS.temps = {
  shell: () => `<div class="card"><h2>Моніторинг у реальному часі</h2>
      <canvas class="chart" id="tChart"></canvas>${legend([['#d4443a', 'макс. температура ACPI-зон, °C (30–105)'], ['#1f5fbf', 'продуктивність CPU, % від базової'], ['#a36700', 'обмеження продуктивності, %']])}
      <div id="tNow" style="margin-top:12px"></div></div>
    <div class="notice info small">Програма не встановлює драйверів, тому використовує лише вбудовані датчики Windows (ACPI-зони) і лічильники продуктивності. Температура ACPI-зони може відрізнятися від температури ядер процесора; на деяких моделях датчики недоступні. Ознаки перегріву: зростання «обмеження продуктивності» і падіння швидкості в тесті CPU.</div>
    <div class="card"><h2>Висновки</h2><div id="fx"></div></div>`,
  mount() { sensorsUse('temps', true); this.on = () => this.paint(); document.addEventListener('sensors', this.on); },
  unmount() { sensorsUse('temps', false); document.removeEventListener('sensors', this.on); },
  paint() {
    const ss = SENS.samples.slice(-200);
    drawChart($('#tChart'), [
      { data: ss.map(maxZone), color: '#d4443a', min: 30, max: 105 },
      { data: ss.map((s) => (has(s.perf) ? s.perf : null)), color: '#1f5fbf', min: 0, max: 200 },
      { data: ss.map((s) => (has(s.limit) ? s.limit : null)), color: '#a36700', min: 0, max: 100 },
    ]);
    const s = lastSample();
    if (!s) { set('tNow', '<p class="muted">Очікуємо дані датчиків…</p>'); return; }
    set('tNow', `<div class="grid3">${arr(s.zones).map((z) => `<div class="stat"><span class="v">${z.c.toFixed(0)} °C</span><span class="l">${esc(z.name)}</span></div>`).join('') || '<div class="muted">Температурні зони недоступні</div>'}
      ${has(s.perf) ? `<div class="stat"><span class="v">${Math.round(s.perf)}%</span><span class="l">продуктивність CPU (≈${Math.round((s.baseMHz || 0) * s.perf / 100)} МГц)</span></div>` : ''}
      ${has(s.util) ? `<div class="stat"><span class="v">${Math.round(Math.min(100, s.util))}%</span><span class="l">завантаження CPU</span></div>` : ''}
      ${has(s.limit) ? `<div class="stat"><span class="v">${Math.round(s.limit)}%</span><span class="l">обмеження продуктивності</span></div>` : ''}</div>`);
  },
  update() { this.paint(); set('fx', findingsHTML(['temps'], { emptyText: 'Дані накопичуються…' })); },
};

// ------------------------------------------------------------------ Корпус
VIEWS.case = {
  shell: () => `<div class="notice info">Ці ознаки не можна надійно оцінити програмно — потрібен фізичний огляд при хорошому освітленні. Позначте результат кожного пункту.</div>
    <div class="card">${manualHTML(['case.body', 'case.hinges', 'case.repair', 'case.liquid', 'case.screws', 'case.fans', 'case.charger'])}</div>
    <div class="card small"><h3>Підказки</h3><ul class="rules">
      <li>Відкрийте й закрийте кришку кілька разів: петлі мають працювати плавно, без хрусту, рамка не повинна розходитися.</li>
      <li>Огляньте гвинти на дні: зірвані шліци й подряпини навколо — ознака розбирання.</li>
      <li>Сліди рідини: липкі або тугі клавіші, плями під клавішами, зелений наліт у роз'ємах.</li>
      <li>Порівняйте напругу й потужність на блоці живлення з наклейкою на ноутбуці.</li>
      <li>Вентилятори оцінюйте під час тесту CPU/GPU: рівний шум — норма; скрегіт, дзижчання, клацання — знос підшипника.</li></ul></div>`,
};

// ------------------------------------------------------------------ Звіт
VIEWS.report = {
  shell: () => `<div id="rep-v"></div>
    <div class="card"><h2>Сформувати звіт</h2>
      <p>Звіт у форматах HTML і PDF буде збережено на флешці в папці <b id="rep-path"></b>.</p>
      <div class="row"><button class="btn primary big" id="repGen">Сформувати звіт</button><span id="rep-st"></span></div>
      <div id="rep-files" style="margin-top:14px"></div></div>
    <div class="grid2"><div class="card"><h2>Покриття перевірки</h2><div id="rep-cov"></div></div>
      <div class="card"><h2>Усі попередження</h2><div id="rep-fx"></div></div></div>`,
  mount() {
    $('#repGen').onclick = async () => {
      $('#repGen').disabled = true; set('rep-st', '<span class="spin"></span> Формуємо звіт (PDF може зайняти до хвилини)…');
      try {
        const r = await api('/api/report', {});
        if (r.error) toast('Помилка: ' + r.error);
        else { toast('Звіт збережено.'); if (r.pdfNote) toast(r.pdfNote, 8000); }
      } catch (e) { toast(e.message); }
      $('#repGen').disabled = false; set('rep-st', '');
      refresh();
    };
  },
  update() {
    const sum = S.summary;
    set('rep-v', `<div class="verdict ${sum.risk}"><div class="label">${esc(sum.riskLabel)}</div><div>${esc(sum.conclusion)}</div>
      <div class="row small" style="margin-top:8px"><span>Критичних: <b>${sum.crit}</b></span><span>Попереджень: <b>${sum.warn}</b></span><span>Виконано перевірок: <b>${sum.coveredPct}%</b></span><span>Оцінка (довідково): <b>${sum.score}/100</b></span></div></div>`);
    set('rep-path', esc(S.paths.reports));
    const link = (f) => `/reports/${encodeURIComponent(f)}?t=${TOKEN}`;
    const reps = arr(S.session.reports).slice().reverse();
    set('rep-files', reps.length ? `<div class="tile-list">${reps.map((r) => `<div class="tile"><span class="grow">${esc(new Date(r.time).toLocaleString('uk-UA'))}</span>
      <a class="btn" href="${link(r.html)}" target="_blank">Відкрити HTML</a>${r.pdf ? `<a class="btn" href="${link(r.pdf)}" target="_blank">Відкрити PDF</a>` : '<span class="small muted">PDF: використайте «Друк → Зберегти як PDF» у HTML-звіті</span>'}</div>`).join('')}</div>` : '');
    set('rep-cov', `<div class="tile-list">${sum.coverage.map((c) => `<div class="tile"><span>${c.done ? '✔' : '○'}</span><span class="grow">${esc(c.title)}</span><span class="small muted">${{ auto: 'авто', test: 'тест', manual: 'ручна' }[c.kind]}</span></div>`).join('')}</div>`);
    const imp = (S.findings || []).filter((f) => f.sev === 'crit' || f.sev === 'warn');
    set('rep-fx', imp.length ? `<div class="findings">${imp.map((f) => `<div class="finding ${f.sev}"><span class="ic">${SEV_ICON[f.sev]}</span><div><div class="t">${esc(f.title)}</div>${f.detail ? `<div class="d">${esc(f.detail)}</div>` : ''}</div><span class="src">${SRC[f.source]}</span></div>`).join('')}</div>` : '<p class="muted">Попереджень немає.</p>');
  },
};

// ------------------------------------------------------------------ старт
if (!TOKEN) document.body.innerHTML = '<p style="padding:40px">Відкрийте програму через LaptopCheck.exe.</p>';
else loop();
