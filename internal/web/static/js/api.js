// TaskFlow API Client
// 封装所有后端调用，处理 {code, message, data} 信封格式

const API = {
  _base: '/api',

  async request(method, path, body) {
    const opts = {
      method,
      headers: {},
    };
    if (body !== undefined) {
      opts.headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(body);
    }
    const res = await fetch(this._base + path, opts);
    let json;
    try {
      json = await res.json();
    } catch (e) {
      throw new Error('服务器响应格式错误 (' + res.status + ')');
    }
    if (!res.ok || json.code !== 0) {
      throw new Error(json.message || `请求失败 (${json.code || res.status})`);
    }
    return json.data;
  },

  _query(params) {
    const usp = new URLSearchParams();
    for (const [k, v] of Object.entries(params)) {
      if (v !== undefined && v !== null && v !== '') {
        usp.set(k, v);
      }
    }
    const s = usp.toString();
    return s ? '?' + s : '';
  },

  // ── Events ──────────────────────────────────────────

  listEvents(params = {}) {
    return this.request('GET', '/events' + this._query(params));
  },

  getEvent(id) {
    return this.request('GET', `/events/${id}`);
  },

  createEvent(data) {
    return this.request('POST', '/events', data);
  },

  updateEvent(id, data) {
    return this.request('PATCH', `/events/${id}`, data);
  },

  deleteEvent(id) {
    return this.request('DELETE', `/events/${id}`);
  },

  changeEventStatus(id, status) {
    return this.request('POST', `/events/${id}/status`, { status });
  },

  completeEvent(id, conclusion_notes) {
    return this.request('POST', `/events/${id}/complete`, { conclusion_notes });
  },

  abandonEvent(id, conclusion_notes) {
    return this.request('POST', `/events/${id}/abandon`, { conclusion_notes });
  },

  reopenEvent(id, new_deadline) {
    return this.request('POST', `/events/${id}/reopen`, { new_deadline });
  },

  extendEvent(id, new_deadline, reason) {
    return this.request('POST', `/events/${id}/extend`, { new_deadline, reason });
  },

  jumpEvent(id, data) {
    return this.request('POST', `/events/${id}/jump`, data);
  },

  getEventTags(id) {
    return this.request('GET', `/events/${id}/tags`);
  },

  // ── Stages ──────────────────────────────────────────

  listStages(eventId) {
    return this.request('GET', `/events/${eventId}/stages`);
  },

  getStage(id) {
    return this.request('GET', `/stages/${id}`);
  },

  createStage(eventId, data) {
    return this.request('POST', `/events/${eventId}/stages`, data);
  },

  updateStage(id, data) {
    return this.request('PATCH', `/stages/${id}`, data);
  },

  deleteStage(id) {
    return this.request('DELETE', `/stages/${id}`);
  },

  activateStage(id) {
    return this.request('POST', `/stages/${id}/activate`);
  },

  completeStage(id, conclusion_notes) {
    return this.request('POST', `/stages/${id}/complete`, { conclusion_notes });
  },

  skipStage(id, conclusion_notes) {
    return this.request('POST', `/stages/${id}/skip`, { conclusion_notes });
  },

  appendStageLog(id, content) {
    return this.request('POST', `/stages/${id}/log`, { content });
  },

  // ── Dashboard ───────────────────────────────────────

  getToday() {
    return this.request('GET', '/dashboard/today');
  },

  getQuadrant() {
    return this.request('GET', '/dashboard/quadrant');
  },

  getProgress() {
    return this.request('GET', '/dashboard/progress');
  },

  // ── Tags ────────────────────────────────────────────

  listTags() {
    return this.request('GET', '/tags');
  },

  getTag(id) {
    return this.request('GET', `/tags/${id}`);
  },

  createTag(data) {
    return this.request('POST', '/tags', data);
  },

  updateTag(id, data) {
    return this.request('PATCH', `/tags/${id}`, data);
  },

  deleteTag(id) {
    return this.request('DELETE', `/tags/${id}`);
  },

  // ── Inbox ───────────────────────────────────────────

  listInbox(params = {}) {
    return this.request('GET', '/inbox' + this._query(params));
  },

  getInbox(id) {
    return this.request('GET', `/inbox/${id}`);
  },

  readInbox(id) {
    return this.request('PATCH', `/inbox/${id}/read`);
  },

  readAllInbox() {
    return this.request('POST', '/inbox/read-all');
  },

  clearInbox(id) {
    return this.request('DELETE', `/inbox/${id}`);
  },

  clearAllInbox() {
    return this.request('POST', '/inbox/clear-all');
  },

  // ── Logs ────────────────────────────────────────────

  listLogs(params = {}) {
    return this.request('GET', '/logs' + this._query(params));
  },

  getLog(id) {
    return this.request('GET', `/logs/${id}`);
  },

  // ── Config ──────────────────────────────────────────

  getConfig() {
    return this.request('GET', '/config');
  },

  updateConfig(data) {
    return this.request('PATCH', '/config', data);
  },

  // ── Export ──────────────────────────────────────────

  async exportEvents(format = 'json') {
    const res = await fetch(this._base + '/export/events?format=' + format);
    return res;
  },

  async exportReport(format = 'json') {
    const res = await fetch(this._base + '/export/report?format=' + format);
    return res;
  },
};
