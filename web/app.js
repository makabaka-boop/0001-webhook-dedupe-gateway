let currentPage = 1;
const pageSize = 20;
const sourceFilter = document.getElementById('filter-source');
const statusFilter = document.getElementById('filter-status');

function show(view) {
  document.querySelectorAll('.view').forEach(v => v.classList.remove('active'));
  document.getElementById(view).classList.add('active');
  if (view === 'dashboard') loadStats();
  if (view === 'events') loadEvents();
  if (view === 'sources') loadSources();
}

document.querySelectorAll('nav a').forEach(a => {
  a.addEventListener('click', e => {
    e.preventDefault();
    show(a.dataset.view);
  });
});

async function api(path, opts) {
  const res = await fetch(path, opts);
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.message || res.statusText);
  }
  return res.json();
}

async function loadStats() {
  try {
    const s = await api('/api/stats');
    const keys = [
      ['today_total', '今日总量'], ['today_validated', '成功'], ['today_failed', '失败'],
      ['pending_retries', '待重试'], ['dead_letters', '死信'],
      ['deliveries', '投递数'], ['sources', '来源数'], ['avg_latency_ms', '平均耗时(ms)']
    ];
    document.getElementById('stats').innerHTML = keys.map(([k, label]) =>
      `<div class="stat-card"><div class="value">${s[k] ?? 0}</div><div class="label">${label}</div></div>`
    ).join('');
  } catch (e) { console.error(e); }
}

async function loadSources() {
  const sel = document.getElementById('filter-source');
  let current = sel.value;
  const list = await api('/api/sources');
  sel.innerHTML = '<option value="">全部来源</option>' +
    list.map(s => `<option value="${s.name}">${s.name}</option>`).join('');
  sel.value = current;

  const tbody = document.querySelector('#sources-table tbody');
  tbody.innerHTML = list.map(s => `<tr>
    <td>${s.id}</td><td>${s.name}</td><td>${s.signature_algorithm || 'HMAC-SHA256'}</td>
    <td>${s.timestamp_tolerance_seconds}</td>
    <td>${s.enabled ? '启用' : '停用'}</td>
    <td>
      <button onclick="toggleSource(${s.id}, ${s.enabled})">${s.enabled ? '停用' : '启用'}</button>
      <button class="secondary" onclick="rotateSource(${s.id})">轮换密钥</button>
    </td>
  </tr>`).join('');
}

async function toggleSource(id, enabled) {
  const newEnabled = !enabled;
  try {
    await api('/api/sources/' + id, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled: newEnabled })
    });
    loadSources();
  } catch (e) { alert('更新失败: ' + e.message); }
}

async function rotateSource(id) {
  const secret = prompt('输入新密钥:');
  if (!secret) return;
  try {
    await api('/api/sources/' + id + '/rotate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ secret })
    });
    alert('密钥已轮换');
    loadSources();
  } catch (e) { alert('轮换失败: ' + e.message); }
}

async function loadEvents() {
  const q = new URLSearchParams({
    source: sourceFilter.value, status: statusFilter.value,
    from: document.getElementById('filter-from').value || '',
    to: document.getElementById('filter-to').value || '',
    page: currentPage, size: pageSize
  });
  const data = await api('/api/events?' + q);
  const tbody = document.querySelector('#events-table tbody');
  tbody.innerHTML = data.items.map(e => `<tr>
    <td>${e.id}</td><td>${e.source_name}</td><td>${e.event_id}</td>
    <td>${e.status}</td><td>${e.received_at}</td>
    <td><a href="#detail" onclick="openDetail(${e.id})">详情</a></td>
  </tr>`).join('');
  document.getElementById('page-info').textContent = `第 ${data.page} 页 / 共 ${Math.ceil(data.total / data.size)} 页`;
}

async function openDetail(id) {
  show('detail');
  const d = await api('/api/events/' + id);
  const el = document.getElementById('event-detail');
  const norm = d.normalized_payload ? JSON.stringify(JSON.parse(d.normalized_payload), null, 2) : '(空)';
  const deliveries = (d.deliveries || []).map(x =>
    `<tr><td>${x.attempt_no}</td><td>${x.status}</td><td>${x.response_status}</td><td>${x.created_at}</td><td>${x.error_message || ''}</td></tr>`).join('');
  const replays = (d.replay_history || []).map(x =>
    `<tr><td>${x.trigger_type}</td><td>${x.result}</td><td>${x.created_at}</td></tr>`).join('');
  const replayBtn = d.status === 'failed'
    ? `<button onclick="replay(${id})">手动重放</button>` : '';

  el.innerHTML = `
    <div class="detail-box"><h3>事件 #${d.id}</h3>
      <p>来源: ${d.source_name} | 事件ID: ${d.event_id} | 状态: ${d.status}</p>
      <p>错误: ${d.error_code || ''} ${d.error_message || ''}</p>
      <p>去重键: ${d.dedup_key}</p>
      ${replayBtn}
    </div>
    <div class="detail-box"><h3>规范化事件</h3><pre>${norm}</pre></div>
    <div class="detail-box"><h3>投递日志</h3>
      <table><thead><tr><th>尝试</th><th>状态</th><th>响应</th><th>时间</th><th>错误</th></tr></thead>
      <tbody>${deliveries}</tbody></table>
    </div>
    <div class="detail-box"><h3>重放历史</h3>
      <table><thead><tr><th>类型</th><th>结果</th><th>时间</th></tr></thead>
      <tbody>${replays}</tbody></table>
    </div>`;
}

async function replay(id) {
  try {
    const r = await api('/api/events/' + id + '/replay', { method: 'POST' });
    alert('重放已入队: ' + r.replay_id);
    openDetail(id);
  } catch (e) { alert('重放失败: ' + e.message); }
}

document.getElementById('btn-refresh').addEventListener('click', loadEvents);
document.getElementById('btn-prev').addEventListener('click', () => { if (currentPage > 1) { currentPage--; loadEvents(); } });
document.getElementById('btn-next').addEventListener('click', () => { currentPage++; loadEvents(); });
sourceFilter.addEventListener('change', () => { currentPage = 1; loadEvents(); });
statusFilter.addEventListener('change', () => { currentPage = 1; loadEvents(); });
document.getElementById('filter-from').addEventListener('change', () => { currentPage = 1; loadEvents(); });
document.getElementById('filter-to').addEventListener('change', () => { currentPage = 1; loadEvents(); });

document.getElementById('source-form').addEventListener('submit', async e => {
  e.preventDefault();
  try {
    await api('/api/sources', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name: document.getElementById('src-name').value,
        secret: document.getElementById('src-secret').value,
        timestamp_tolerance_seconds: parseInt(document.getElementById('src-tolerance').value) || 300
      })
    });
    e.target.reset();
    document.getElementById('src-tolerance').value = 300;
    loadSources();
  } catch (err) { alert('新增失败: ' + err.message); }
});

window.openDetail = openDetail;
window.replay = replay;
window.toggleSource = toggleSource;
window.rotateSource = rotateSource;

show('dashboard');
