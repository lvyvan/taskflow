// TaskFlow 页面模块（纯原生 JS）

var Pages = {};
var ContentActions = {};

// ── Today ─────────────────────────────────────────────

Pages.today = {
  render: function () {
    return '<div class="page-header"><h1>📅 今日待办</h1></div>' +
      '<div id="today-content"><div class="loading">加载中...</div></div>';
  },
  bind: function () {
    API.getToday().then(function (data) {
      var stages = (data && data.stages) || [];
      var s = (data && data.summary) || { total: 0, overdue: 0, today_deadline: 0 };
      var html = '<div class="summary">' +
        '<div class="summary-item"><div class="summary-value">' + s.total + '</div><div class="summary-label">待办</div></div>' +
        '<div class="summary-item"><div class="summary-value" style="color:var(--red-6)">' + s.overdue + '</div><div class="summary-label">逾期</div></div>' +
        '<div class="summary-item"><div class="summary-value" style="color:var(--yellow-6)">' + s.today_deadline + '</div><div class="summary-label">今日截止</div></div>' +
        '</div>';
      if (stages.length === 0) {
        html += '<div class="empty">今日暂无待办 🎉</div>';
      } else {
        for (var i = 0; i < stages.length; i++) {
          var st = stages[i];
          var overdue = st.overdue_days > 0 ? '<span style="color:var(--red-6);margin-left:8px">逾期 ' + st.overdue_days + ' 天</span>' : '';
          html += '<div class="card" data-action="go-event" data-id="' + st.event_id + '">' +
            '<div class="card-header">' +
              '<span class="priority ' + priorityClass(st) + '">' + priorityMark(st) + '</span>' +
              '<span class="card-title">' + escapeHtml(st.event_name) + '</span>' +
              '<span class="card-id">#' + st.event_id + '</span>' +
            '</div>' +
            '<div class="card-body">' + escapeHtml(st.stage_name) + overdue + '</div>' +
            '<div class="card-meta"><span>截止: ' + formatDate(st.deadline) + '</span><span>' + categoryText(st.category) + '</span></div>' +
            '<div class="btn-group" style="margin-top:10px"><button class="btn btn-primary btn-sm" data-action="complete-stage" data-id="' + st.stage_id + '">✓ 完成</button></div>' +
          '</div>';
        }
      }
      $('#today-content').innerHTML = html;
    }).catch(function (e) { $('#today-content').innerHTML = '<div class="empty">加载失败: ' + escapeHtml(e.message) + '</div>'; });
  },
};

ContentActions['go-event'] = function (id) { Router.navigate('#/events/' + id); };
ContentActions['complete-stage'] = function (id) {
  promptDialog('完成阶段', '输入结语...').then(function (n) {
    if (!n) { toast('必须填写结语', 'error'); return; }
    API.completeStage(id, n).then(function () { toast('阶段已完成'); Router.resolve(); }).catch(function (e) { toast('操作失败: ' + e.message, 'error'); });
  });
};

// ── Events ────────────────────────────────────────────

Pages.events = {
  _filter: { q: '', status: '', category: '' },
  _page: 1,

  render: function () {
    return '<div class="page-header"><h1>📋 事件</h1><button class="btn btn-primary" data-action="show-create-event">+ 新建</button></div>' +
      '<div class="search-bar">' +
        '<input class="form-input search-input" id="ev-search" placeholder="搜索事件...">' +
        '<select class="form-select filter-select" id="ev-status"><option value="">全部状态</option><option value="pending">待开始</option><option value="active">进行中</option><option value="paused">已暂停</option><option value="completed">已完成</option><option value="abandoned">已放弃</option></select>' +
        '<select class="form-select filter-select" id="ev-category"><option value="">全部分类</option><option value="work">工作</option><option value="study">学习</option><option value="exercise">运动</option><option value="life">生活</option></select>' +
      '</div>' +
      '<div id="events-content"><div class="loading">加载中...</div></div>';
  },

  bind: function () {
    var self = this;
    var search = $('#ev-search'), status = $('#ev-status'), category = $('#ev-category');
    search.value = self._filter.q;
    status.value = self._filter.status;
    category.value = self._filter.category;
    search.onkeyup = function (e) { if (e.key === 'Enter') { self._filter.q = search.value; self._page = 1; self.load(); } };
    status.onchange = function () { self._filter.status = status.value; self._page = 1; self.load(); };
    category.onchange = function () { self._filter.category = category.value; self._page = 1; self.load(); };
    self.load();
  },

  load: function () {
    var self = this;
    var params = { page: self._page, page_size: 20 };
    if (self._filter.q) params.q = self._filter.q;
    if (self._filter.status) params.status = self._filter.status;
    if (self._filter.category) params.category = self._filter.category;
    API.listEvents(params).then(function (res) {
      var events, totalPages;
      if (Array.isArray(res)) { events = res; totalPages = 1; }
      else { events = (res && res.data) || []; totalPages = (res && res.total_pages) || 1; }
      self._totalPages = totalPages;
      var html = '';
      for (var i = 0; i < events.length; i++) {
        var e = events[i];
        var tags = (e.tags && e.tags.length) ? '<span>' + e.tags.map(escapeHtml).join(' · ') + '</span>' : '';
        html += '<div class="card" data-action="go-event" data-id="' + e.id + '">' +
          '<div class="card-header">' +
            '<span class="priority ' + priorityClass(e) + '">' + priorityMark(e) + '</span>' +
            '<span class="card-title">' + escapeHtml(e.name) + '</span>' +
            '<span class="status status-' + e.status + '">' + statusText(e.status) + '</span>' +
          '</div>' +
          (e.description ? '<div class="card-body" style="margin-bottom:6px">' + escapeHtml(e.description) + '</div>' : '') +
          '<div class="card-meta"><span>截止: ' + formatDate(e.deadline) + '</span><span>' + categoryText(e.category) + '</span>' + tags + '</div>' +
        '</div>';
      }
      if (events.length === 0) html += '<div class="empty">暂无事件</div>';
      if (totalPages > 1) {
        html += '<div class="pagination">' +
          '<button ' + (self._page <= 1 ? 'disabled' : '') + ' data-action="ev-prev">上一页</button>' +
          '<span class="current">' + self._page + ' / ' + totalPages + '</span>' +
          '<button ' + (self._page >= totalPages ? 'disabled' : '') + ' data-action="ev-next">下一页</button>' +
        '</div>';
      }
      $('#events-content').innerHTML = html;
    }).catch(function (e) { $('#events-content').innerHTML = '<div class="empty">加载失败</div>'; });
  },
};

ContentActions['show-create-event'] = function () {
  var root = $('#modal-root');
  root.innerHTML =
    '<div class="modal-overlay">' +
      '<div class="modal">' +
        '<div class="modal-title">新建事件</div>' +
        '<div class="form-group"><label class="form-label">名称 *</label><input class="form-input" id="cf-name"></div>' +
        '<div class="form-group"><label class="form-label">描述</label><textarea class="form-textarea" id="cf-desc" rows="2"></textarea></div>' +
        '<div class="form-row">' +
          '<div class="form-group"><label class="form-label">分类</label><select class="form-select" id="cf-cat"><option value="work">工作</option><option value="study">学习</option><option value="exercise">运动</option><option value="life">生活</option></select></div>' +
          '<div class="form-group"><label class="form-label">类型</label><select class="form-select" id="cf-type"><option value="once">一次性</option><option value="recurring">周期性</option></select></div>' +
        '</div>' +
        '<div class="form-row">' +
          '<div class="form-group"><label class="form-label">计划开始</label><input class="form-input" type="date" id="cf-start"></div>' +
          '<div class="form-group"><label class="form-label">截止日期</label><input class="form-input" type="date" id="cf-deadline"></div>' +
        '</div>' +
        '<div class="form-row">' +
          '<div class="form-group"><label class="form-label">重要</label><label class="toggle"><input type="checkbox" id="cf-imp"><span class="toggle-slider"></span></label></div>' +
          '<div class="form-group"><label class="form-label">紧急</label><label class="toggle"><input type="checkbox" id="cf-urg"><span class="toggle-slider"></span></label></div>' +
        '</div>' +
        '<div class="modal-actions"><button class="btn" data-action="close-modal">取消</button><button class="btn btn-primary" data-action="create-event">创建</button></div>' +
      '</div>' +
    '</div>';
};

ContentActions['close-modal'] = function () { $('#modal-root').innerHTML = ''; };

ContentActions['create-event'] = function () {
  var name = $('#cf-name').value.trim();
  if (!name) { toast('请输入事件名称', 'error'); return; }
  var data = {
    name: name, description: $('#cf-desc').value, category: $('#cf-cat').value,
    type: $('#cf-type').value, plan_start_date: $('#cf-start').value || undefined,
    deadline: $('#cf-deadline').value || undefined,
    important: !!$('#cf-imp').checked, urgent: !!$('#cf-urg').checked,
  };
  API.createEvent(data).then(function () { toast('事件已创建'); $('#modal-root').innerHTML = ''; Router.resolve(); }).catch(function (e) { toast('创建失败: ' + e.message, 'error'); });
};

ContentActions['ev-prev'] = function () { if (Pages.events._page > 1) { Pages.events._page--; Pages.events.load(); } };
ContentActions['ev-next'] = function () { if (Pages.events._page < Pages.events._totalPages) { Pages.events._page++; Pages.events.load(); } };

// ── Event Detail ──────────────────────────────────────

Pages.eventDetail = {
  render: function () {
    return '<div class="page-header"><div style="display:flex;align-items:center;gap:12px">' +
      '<a href="#/events" style="color:var(--gray-5);text-decoration:none;font-size:18px">←</a>' +
      '<h1 id="ed-title"></h1><span id="ed-status" class="status"></span></div></div>' +
      '<div id="ed-content"><div class="loading">加载中...</div></div>';
  },

  bind: function () {
    var id = State.params.id;
    if (!id) { $('#ed-content').innerHTML = '<div class="empty">未指定事件</div>'; return; }
    this.load(id);
  },

  load: function (id) {
    var self = this;
    Promise.all([API.getEvent(id), API.listStages(id)]).then(function (results) {
      var ev = results[0], stages = Array.isArray(results[1]) ? results[1] : [];
      if (!ev) { $('#ed-content').innerHTML = '<div class="empty">事件不存在</div>'; return; }
      $('#ed-title').textContent = ev.name;
      $('#ed-status').className = 'status status-' + ev.status;
      $('#ed-status').textContent = statusText(ev.status);
      self.renderDetail(ev, stages);
    }).catch(function (e) { $('#ed-content').innerHTML = '<div class="empty">加载失败</div>'; });
  },

  renderDetail: function (ev, stages) {
    var html = '<div class="card" style="cursor:default">' +
      '<div class="card-header"><span class="priority ' + priorityClass(ev) + '">' + priorityMark(ev) + '</span>' +
      '<span class="card-title" style="font-size:18px">' + escapeHtml(ev.name) + '</span>' +
      '<span>' + categoryText(ev.category) + '</span><span class="card-id">#' + ev.id + '</span></div>';
    if (ev.description) html += '<div class="card-body" style="margin-bottom:10px;font-size:15px">' + escapeHtml(ev.description) + '</div>';
    // 紧凑信息网格
    html += '<div style="display:flex;flex-wrap:wrap;gap:6px 20px;font-size:14px;color:var(--gray-6)">';
    html += '<span>类型: <b style="color:var(--gray-8)">' + (ev.type === 'once' ? '一次性' : '周期性') + '</b></span>';
    html += '<span>计划开始: <b style="color:var(--gray-8)">' + formatDate(ev.plan_start_date) + '</b></span>';
    html += '<span>截止日期: <b style="color:var(--gray-8)">' + formatDate(ev.deadline) + '</b></span>';
    if (ev.delay_count > 0) html += '<span style="color:var(--yellow-6)">延期 ' + ev.delay_count + ' 次</span>';
    html += '<span>创建: <b style="color:var(--gray-8)">' + formatDate(ev.created_at) + '</b></span>';
    html += '</div>';
    if (ev.tags && ev.tags.length) {
      html += '<div style="margin-top:10px;display:flex;gap:6px;flex-wrap:wrap">';
      for (var i = 0; i < ev.tags.length; i++) html += '<span class="tag">' + escapeHtml(ev.tags[i]) + '</span>';
      html += '</div>';
    }
    if (ev.note) html += '<div style="margin-top:10px;padding:10px 14px;background:var(--gray-1);border-radius:var(--radius-2);font-size:14px;color:var(--gray-7);border-left:3px solid var(--gray-4)">' + escapeHtml(ev.note) + '</div>';
    if (ev.conclusion_notes) html += '<div style="margin-top:10px;padding:10px 14px;background:var(--green-1);border-radius:var(--radius-2);font-size:14px;border-left:3px solid var(--green-6)"><strong style="color:var(--green-6)">结语: </strong>' + escapeHtml(ev.conclusion_notes) + '</div>';
    html += '</div>';

    // 操作按钮
    var isTerminal = ev.status === 'completed' || ev.status === 'jumped' || ev.status === 'abandoned';
    html += '<div class="action-bar">';
    if (!isTerminal) html += '<button class="btn" data-action="ev-edit" data-id="' + ev.id + '">编辑</button>';
    if (ev.status === 'pending') {
      html += '<button class="btn btn-primary" data-action="ev-activate" data-id="' + ev.id + '">激活</button>';
      html += '<button class="btn btn-danger" data-action="ev-delete" data-id="' + ev.id + '">删除</button>';
    } else if (ev.status === 'active') {
      html += '<button class="btn" data-action="ev-pause" data-id="' + ev.id + '">暂停</button>';
      html += '<button class="btn btn-primary" data-action="ev-complete" data-id="' + ev.id + '">完成</button>';
      html += '<button class="btn" data-action="ev-extend" data-id="' + ev.id + '">延期</button>';
      html += '<button class="btn btn-danger" data-action="ev-abandon" data-id="' + ev.id + '">放弃</button>';
    } else if (ev.status === 'paused') {
      html += '<button class="btn btn-primary" data-action="ev-activate" data-id="' + ev.id + '">恢复</button>';
    } else if (ev.status === 'awaiting_completion') {
      html += '<button class="btn btn-primary" data-action="ev-complete" data-id="' + ev.id + '">验收完成</button>';
      html += '<button class="btn" data-action="ev-reopen" data-id="' + ev.id + '">重开</button>';
      html += '<button class="btn btn-danger" data-action="ev-abandon" data-id="' + ev.id + '">放弃</button>';
    }
    html += '</div>';

    // 阶段
    var done = stages.filter(function (s) { return s.status === 'completed' || s.status === 'skipped'; }).length;
    var pct = stages.length ? Math.round(done * 100 / stages.length) : 0;
    html += '<div style="margin-top:24px"><div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px">' +
      '<h2 style="font-size:16px">阶段</h2>' +
      '<button class="btn btn-sm" data-action="add-stage" data-id="' + ev.id + '">+ 添加</button></div>';
    if (stages.length > 0) {
      html += '<div class="progress-bar"><div class="progress-fill' + (pct === 100 ? ' complete' : '') + '" style="width:' + pct + '%"></div></div>';
      html += '<div style="font-size:12px;color:var(--gray-5);margin-bottom:12px">' + done + '/' + stages.length + ' 完成 (' + pct + '%)</div>';
    }
    for (var j = 0; j < stages.length; j++) {
      var s = stages[j];
      html += '<div class="card" style="cursor:default">' +
        '<div class="card-header"><span class="status status-' + (s.status === 'skipped' ? 'jumped' : s.status) + '">' + stageStatusText(s.status) + '</span>' +
        '<span class="card-title">' + escapeHtml(s.name || '') + '</span><span class="card-id">#' + s.id + '</span></div>';
      if (s.description) html += '<div class="card-body">' + escapeHtml(s.description) + '</div>';
      html += '<div class="card-meta"><span>计划: ' + formatDate(s.plan_date) + '</span>';
      if (s.deadline) html += '<span>截止: ' + formatDate(s.deadline) + '</span>';
      html += '</div>';
      if (s.conclusion_notes) html += '<div style="margin-top:6px;font-size:13px;color:var(--green-6)">' + escapeHtml(s.conclusion_notes) + '</div>';
      if (s.progress_log) html += '<div style="margin-top:6px;font-size:12px;color:var(--gray-5);white-space:pre-wrap">' + escapeHtml(s.progress_log) + '</div>';
      html += '<div class="btn-group" style="margin-top:8px">';
      html += '<button class="btn btn-sm" data-action="st-edit" data-id="' + s.id + '">编辑</button>';
      if (s.status === 'pending') {
        html += '<button class="btn btn-sm" data-action="st-activate" data-id="' + s.id + '">激活</button>';
        html += '<button class="btn btn-sm btn-danger" data-action="st-delete" data-id="' + s.id + '">删除</button>';
      } else if (s.status === 'active') {
        html += '<button class="btn btn-sm btn-primary" data-action="st-complete" data-id="' + s.id + '">完成</button>';
        html += '<button class="btn btn-sm" data-action="st-skip" data-id="' + s.id + '">跳过</button>';
        html += '<button class="btn btn-sm" data-action="st-log" data-id="' + s.id + '">记录</button>';
      }
      html += '</div></div>';
    }
    if (stages.length === 0) html += '<div class="empty">暂无阶段</div>';
    html += '</div>';
    $('#ed-content').innerHTML = html;
  },
};

ContentActions['ev-activate'] = function (id) { API.changeEventStatus(id, 'active').then(function () { toast('已激活'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); };
ContentActions['ev-pause'] = function (id) { API.changeEventStatus(id, 'paused').then(function () { toast('已暂停'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); };
ContentActions['ev-complete'] = function (id) { promptDialog('完成事件', '输入结语（必填）').then(function (n) { if (!n) { toast('必须填写结语', 'error'); return; } API.completeEvent(id, n).then(function () { toast('已完成'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); }); };
ContentActions['ev-abandon'] = function (id) { promptDialog('放弃事件', '输入结语（必填）').then(function (n) { if (!n) { toast('必须填写结语', 'error'); return; } API.abandonEvent(id, n).then(function () { toast('已放弃'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); }); };
ContentActions['ev-reopen'] = function (id) { API.reopenEvent(id).then(function () { toast('已重开'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); };
ContentActions['ev-delete'] = function (id) { confirmDialog('确定删除此事件？').then(function (ok) { if (!ok) return; API.deleteEvent(id).then(function () { toast('已删除'); Router.navigate('#/events'); }).catch(function (e) { toast(e.message, 'error'); }); }); };
ContentActions['ev-extend'] = function (id) {
  var root = $('#modal-root');
  root.innerHTML = '<div class="modal-overlay"><div class="modal"><div class="modal-title">延期</div>' +
    '<div class="form-group"><label class="form-label">新截止日期 *</label><input class="form-input" type="date" id="ext-deadline"></div>' +
    '<div class="form-group"><label class="form-label">原因 *</label><textarea class="form-textarea" id="ext-reason" rows="2"></textarea></div>' +
    '<div class="modal-actions"><button class="btn" data-action="close-modal">取消</button><button class="btn btn-primary" data-action="do-extend" data-id="' + id + '">确认</button></div>' +
  '</div></div>';
};
ContentActions['do-extend'] = function (id) {
  var dl = $('#ext-deadline').value, reason = $('#ext-reason').value.trim();
  if (!dl) { toast('请选择日期', 'error'); return; }
  if (!reason) { toast('请填写原因', 'error'); return; }
  API.extendEvent(id, dl, reason).then(function () { toast('已延期'); $('#modal-root').innerHTML = ''; Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); });
};

// 编辑事件
ContentActions['ev-edit'] = function (id) {
  API.getEvent(id).then(function (ev) {
    if (!ev) return;
    var root = $('#modal-root');
    root.innerHTML =
      '<div class="modal-overlay"><div class="modal"><div class="modal-title">编辑事件 #' + id + '</div>' +
      '<div class="form-group"><label class="form-label">名称</label><input class="form-input" id="ef-name" value="' + escapeHtml(ev.name) + '"></div>' +
      '<div class="form-group"><label class="form-label">描述</label><textarea class="form-textarea" id="ef-desc" rows="2">' + escapeHtml(ev.description || '') + '</textarea></div>' +
      '<div class="form-row">' +
        '<div class="form-group"><label class="form-label">分类</label><select class="form-select" id="ef-cat">' +
          '<option value="work"' + (ev.category === 'work' ? ' selected' : '') + '>工作</option>' +
          '<option value="study"' + (ev.category === 'study' ? ' selected' : '') + '>学习</option>' +
          '<option value="exercise"' + (ev.category === 'exercise' ? ' selected' : '') + '>运动</option>' +
          '<option value="life"' + (ev.category === 'life' ? ' selected' : '') + '>生活</option>' +
        '</select></div>' +
        '<div class="form-group"><label class="form-label">截止日期</label><input class="form-input" type="date" id="ef-deadline" value="' + escapeHtml(ev.deadline || '') + '"></div>' +
      '</div>' +
      '<div class="form-row">' +
        '<div class="form-group"><label class="form-label">计划开始</label><input class="form-input" type="date" id="ef-start" value="' + escapeHtml(ev.plan_start_date || '') + '"></div>' +
        '<div class="form-group"><label class="form-label">备注</label><input class="form-input" id="ef-note" value="' + escapeHtml(ev.note || '') + '"></div>' +
      '</div>' +
      '<div class="form-row">' +
        '<div class="form-group"><label class="form-label">重要</label><label class="toggle"><input type="checkbox" id="ef-imp"' + (ev.important ? ' checked' : '') + '><span class="toggle-slider"></span></label></div>' +
        '<div class="form-group"><label class="form-label">紧急</label><label class="toggle"><input type="checkbox" id="ef-urg"' + (ev.urgent ? ' checked' : '') + '><span class="toggle-slider"></span></label></div>' +
      '</div>' +
      '<div class="modal-actions"><button class="btn" data-action="close-modal">取消</button><button class="btn btn-primary" data-action="save-event-edit" data-id="' + id + '">保存</button></div>' +
    '</div></div>';
  }).catch(function (e) { toast('加载失败: ' + e.message, 'error'); });
};

ContentActions['save-event-edit'] = function (id) {
  var data = {};
  var name = $('#ef-name').value.trim();
  if (!name) { toast('名称不能为空', 'error'); return; }
  data.name = name;
  data.description = $('#ef-desc').value;
  data.category = $('#ef-cat').value;
  data.deadline = $('#ef-deadline').value || null;
  data.plan_start_date = $('#ef-start').value || null;
  data.note = $('#ef-note').value;
  data.important = !!$('#ef-imp').checked;
  data.urgent = !!$('#ef-urg').checked;
  API.updateEvent(id, data).then(function () { toast('已保存'); $('#modal-root').innerHTML = ''; Router.resolve(); }).catch(function (e) { toast('保存失败: ' + e.message, 'error'); });
};
ContentActions['add-stage'] = function (eventId) {
  var root = $('#modal-root');
  root.innerHTML = '<div class="modal-overlay"><div class="modal"><div class="modal-title">添加阶段</div>' +
    '<div class="form-group"><label class="form-label">名称</label><input class="form-input" id="sf-name" placeholder="留空自动生成"></div>' +
    '<div class="form-group"><label class="form-label">描述</label><textarea class="form-textarea" id="sf-desc" rows="2"></textarea></div>' +
    '<div class="form-row"><div class="form-group"><label class="form-label">计划日期 *</label><input class="form-input" type="date" id="sf-plan"></div>' +
    '<div class="form-group"><label class="form-label">截止日期</label><input class="form-input" type="date" id="sf-deadline"></div></div>' +
    '<div class="modal-actions"><button class="btn" data-action="close-modal">取消</button><button class="btn btn-primary" data-action="do-add-stage" data-id="' + eventId + '">添加</button></div>' +
  '</div></div>';
};
ContentActions['do-add-stage'] = function (eventId) {
  var plan = $('#sf-plan').value;
  if (!plan) { toast('请选择计划日期', 'error'); return; }
  var data = { plan_date: plan };
  var name = $('#sf-name').value.trim();
  if (name) data.name = name;
  var desc = $('#sf-desc').value.trim();
  if (desc) data.description = desc;
  var dl = $('#sf-deadline').value;
  if (dl) data.deadline = dl;
  API.createStage(eventId, data).then(function () { toast('已添加'); $('#modal-root').innerHTML = ''; Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); });
};
ContentActions['st-activate'] = function (id) { API.activateStage(id).then(function () { toast('已激活'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); };
ContentActions['st-complete'] = function (id) { API.completeStage(id).then(function () { toast('已完成'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); };
ContentActions['st-skip'] = function (id) { promptDialog('跳过阶段', '输入原因（可选）').then(function (n) { if (n === null) return; API.skipStage(id, n).then(function () { toast('已跳过'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); }); };
ContentActions['st-delete'] = function (id) { confirmDialog('确定删除此阶段？').then(function (ok) { if (!ok) return; API.deleteStage(id).then(function () { toast('已删除'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); }); };
ContentActions['st-log'] = function (id) { promptDialog('记录进度', '输入进度内容...').then(function (t) { if (!t) return; API.appendStageLog(id, t).then(function () { toast('已记录'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); }); };

// 编辑阶段
ContentActions['st-edit'] = function (id) {
  API.getStage(id).then(function (s) {
    if (!s) return;
    var root = $('#modal-root');
    root.innerHTML =
      '<div class="modal-overlay"><div class="modal"><div class="modal-title">编辑阶段 #' + id + '</div>' +
      '<div class="form-group"><label class="form-label">名称</label><input class="form-input" id="sef-name" value="' + escapeHtml(s.name || '') + '"></div>' +
      '<div class="form-group"><label class="form-label">描述</label><textarea class="form-textarea" id="sef-desc" rows="2">' + escapeHtml(s.description || '') + '</textarea></div>' +
      '<div class="form-row">' +
        '<div class="form-group"><label class="form-label">计划日期</label><input class="form-input" type="date" id="sef-plan" value="' + escapeHtml(s.plan_date || '') + '"></div>' +
        '<div class="form-group"><label class="form-label">截止日期</label><input class="form-input" type="date" id="sef-deadline" value="' + escapeHtml(s.deadline || '') + '"></div>' +
      '</div>' +
      '<div class="modal-actions"><button class="btn" data-action="close-modal">取消</button><button class="btn btn-primary" data-action="save-stage-edit" data-id="' + id + '">保存</button></div>' +
    '</div></div>';
  });
};

ContentActions['save-stage-edit'] = function (id) {
  var data = {};
  var name = $('#sef-name').value.trim();
  if (name) data.name = name;
  data.description = $('#sef-desc').value;
  data.plan_date = $('#sef-plan').value || null;
  data.deadline = $('#sef-deadline').value || null;
  API.updateStage(id, data).then(function () { toast('已保存'); $('#modal-root').innerHTML = ''; Router.resolve(); }).catch(function (e) { toast('保存失败: ' + e.message, 'error'); });
};

// ── Quadrant ──────────────────────────────────────────

Pages.quadrant = {
  render: function () { return '<div class="page-header"><h1>📊 四象限</h1></div><div id="q-content"><div class="loading">加载中...</div></div>'; },
  bind: function () {
    API.getQuadrant().then(function (data) {
      var q = (data && data.quadrants) || {};
      var keys = [
        { key: 'important_urgent', title: '🔥 重要且紧急', color: 'var(--red-6)' },
        { key: 'important_not_urgent', title: '📋 重要不紧急', color: 'var(--yellow-6)' },
        { key: 'not_important_urgent', title: '⏰ 紧急不重要', color: 'var(--blue-6)' },
        { key: 'not_important_not_urgent', title: '📌 不重要不紧急', color: 'var(--gray-5)' },
      ];
      var html = '<div class="quadrant-grid">';
      for (var i = 0; i < keys.length; i++) {
        var k = keys[i], info = q[k.key] || { count: 0, events: [] };
        html += '<div class="quadrant-box" style="border-top:3px solid ' + k.color + '">';
        html += '<div class="quadrant-title">' + k.title + ' <span class="quadrant-count">' + info.count + '</span></div>';
        for (var j = 0; j < info.events.length; j++) {
          var ev = info.events[j];
          html += '<div style="padding:6px 0;border-bottom:1px solid var(--gray-2);font-size:13px;cursor:pointer" data-action="go-event" data-id="' + ev.id + '">';
          html += '<span class="status status-' + ev.status + '" style="font-size:11px">' + statusText(ev.status) + '</span> ';
          html += escapeHtml(ev.name) + ' <span style="color:var(--gray-5);font-size:12px">' + ev.deadline + '</span></div>';
        }
        if (info.count === 0) html += '<div style="color:var(--gray-5);font-size:13px;padding:8px 0">无</div>';
        html += '</div>';
      }
      html += '</div>';
      $('#q-content').innerHTML = html;
    }).catch(function (e) { $('#q-content').innerHTML = '<div class="empty">加载失败</div>'; });
  },
};

// ── Progress ──────────────────────────────────────────

Pages.progress = {
  render: function () { return '<div class="page-header"><h1>📈 进度</h1></div><div id="pg-content"><div class="loading">加载中...</div></div>'; },
  bind: function () {
    API.getProgress().then(function (data) {
      var events = Array.isArray(data) ? data : [];
      var sum = events.reduce(function (a, b) { return a + b.progress_percent; }, 0);
      var avg = events.length ? Math.round(sum / events.length) : 0;
      var html = '<div class="summary">' +
        '<div class="summary-item"><div class="summary-value">' + events.length + '</div><div class="summary-label">进行中事件</div></div>' +
        '<div class="summary-item"><div class="summary-value" style="color:var(--green-6)">' + avg + '%</div><div class="summary-label">平均进度</div></div>' +
        '</div>';
      for (var i = 0; i < events.length; i++) {
        var e = events[i];
        html += '<div class="card" data-action="go-event" data-id="' + e.event_id + '">' +
          '<div class="card-header"><span class="status status-' + e.status + '">' + statusText(e.status) + '</span>' +
          '<span class="card-title">' + escapeHtml(e.name) + '</span><span class="card-id">#' + e.event_id + '</span></div>' +
          '<div class="progress-bar"><div class="progress-fill' + (e.progress_percent === 100 ? ' complete' : '') + '" style="width:' + e.progress_percent + '%"></div></div>' +
          '<div class="card-meta"><span>' + e.completed_stages + '/' + e.total_stages + ' 阶段</span>' +
          '<span style="font-weight:600;color:' + (e.progress_percent === 100 ? 'var(--green-6)' : 'var(--blue-6)') + '">' + e.progress_percent + '%</span>' +
          (e.deadline ? '<span>截止: ' + formatDate(e.deadline) + '</span>' : '') + '</div></div>';
      }
      if (events.length === 0) html += '<div class="empty">暂无进行中的事件</div>';
      $('#pg-content').innerHTML = html;
    }).catch(function (e) { $('#pg-content').innerHTML = '<div class="empty">加载失败</div>'; });
  },
};

// ── Inbox ─────────────────────────────────────────────

Pages.inbox = {
  _page: 1,
  render: function () {
    return '<div class="page-header"><h1>✉️ 站内信</h1>' +
      '<div class="btn-group"><button class="btn btn-sm" data-action="inbox-read-all">全部已读</button><button class="btn btn-danger btn-sm" data-action="inbox-clear-all">清空</button></div></div>' +
      '<div id="inbox-content"><div class="loading">加载中...</div></div>';
  },
  bind: function () { this.load(); },
  load: function () {
    var self = this;
    API.listInbox({ page: self._page, page_size: 20 }).then(function (res) {
      var msgs, totalPages;
      if (Array.isArray(res)) { msgs = res; totalPages = 1; }
      else { msgs = (res && res.data) || []; totalPages = (res && res.total_pages) || 1; }
      self._totalPages = totalPages;
      var html = '';
      for (var i = 0; i < msgs.length; i++) {
        var m = msgs[i];
        html += '<div class="card" style="' + (m.is_read ? 'opacity:0.55' : '') + '" data-action="read-inbox" data-id="' + m.id + '">' +
          '<div class="card-header"><span>' + (m.is_read ? '📭' : '📬') + '</span>' +
          '<span class="card-title">' + escapeHtml(m.type) + '</span><span class="card-id">' + m.created_at + '</span></div>' +
          '<div class="card-body">' + escapeHtml(m.content) + '</div>';
        if (m.related_event_id) html += '<div class="card-meta"><span style="color:var(--cyan-6);cursor:pointer" data-action="go-event" data-id="' + m.related_event_id + '">关联事件 #' + m.related_event_id + '</span></div>';
        html += '</div>';
      }
      if (msgs.length === 0) html += '<div class="empty">暂无消息 📭</div>';
      if (totalPages > 1) {
        html += '<div class="pagination"><button ' + (self._page <= 1 ? 'disabled' : '') + ' data-action="inbox-prev">上一页</button>' +
          '<span class="current">' + self._page + ' / ' + totalPages + '</span>' +
          '<button ' + (self._page >= totalPages ? 'disabled' : '') + ' data-action="inbox-next">下一页</button></div>';
      }
      $('#inbox-content').innerHTML = html;
    }).catch(function () { $('#inbox-content').innerHTML = '<div class="empty">加载失败</div>'; });
  },
};

ContentActions['read-inbox'] = function (id) { API.readInbox(id).then(function () { Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); };
ContentActions['inbox-read-all'] = function () { API.readAllInbox().then(function () { toast('全部已读'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); };
ContentActions['inbox-clear-all'] = function () { confirmDialog('确定清空所有消息？').then(function (ok) { if (!ok) return; API.clearAllInbox().then(function () { toast('已清空'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); }); };
ContentActions['inbox-prev'] = function () { if (Pages.inbox._page > 1) { Pages.inbox._page--; Pages.inbox.load(); } };
ContentActions['inbox-next'] = function () { if (Pages.inbox._page < Pages.inbox._totalPages) { Pages.inbox._page++; Pages.inbox.load(); } };

// ── Tags ──────────────────────────────────────────────

Pages.tags = {
  render: function () {
    return '<div class="page-header"><h1>🏷️ 标签</h1><button class="btn btn-primary" data-action="tag-create">+ 新建</button></div>' +
      '<div id="tags-content"><div class="loading">加载中...</div></div>';
  },
  bind: function () { this.load(); },
  load: function () {
    API.listTags().then(function (tags) {
      tags = tags || [];
      var html = '';
      for (var i = 0; i < tags.length; i++) {
        var t = tags[i];
        html += '<div class="card" style="cursor:default"><div class="card-header">' +
          '<span style="width:12px;height:12px;border-radius:50%;display:inline-block;background:' + (t.color || 'var(--gray-5)') + '"></span>' +
          '<span class="card-title">' + escapeHtml(t.name) + '</span>' +
          '<div class="btn-group"><button class="btn btn-sm" data-action="tag-edit" data-id="' + t.id + '">编辑</button>' +
          '<button class="btn btn-sm btn-danger" data-action="tag-delete" data-id="' + t.id + '">删除</button></div></div>';
        if (t.description) html += '<div class="card-body">' + escapeHtml(t.description) + '</div>';
        html += '<div class="card-meta"><span>创建: ' + formatDate(t.created_at) + '</span></div></div>';
      }
      if (tags.length === 0) html += '<div class="empty">暂无标签</div>';
      $('#tags-content').innerHTML = html;
    }).catch(function () { $('#tags-content').innerHTML = '<div class="empty">加载失败</div>'; });
  },
};

ContentActions['tag-create'] = function () { showTagModal(null); };
ContentActions['tag-edit'] = function (id) { API.getTag(id).then(function (t) { showTagModal(t); }).catch(function (e) { toast('加载失败: ' + e.message, 'error'); }); };
ContentActions['tag-delete'] = function (id) { confirmDialog('确定删除此标签？').then(function (ok) { if (!ok) return; API.deleteTag(id).then(function () { toast('已删除'); Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); }); }); };

function showTagModal(tag) {
  var colors = ['#1677ff','#52c41a','#faad14','#ff4d4f','#722ed1','#13c2c2','#fa8c16','#eb2f96','#868e96'];
  var root = $('#modal-root');
  var sel = (tag && tag.color) || colors[0];
  var html = '<div class="modal-overlay"><div class="modal"><div class="modal-title">' + (tag ? '编辑标签' : '新建标签') + '</div>' +
    '<div class="form-group"><label class="form-label">名称 *</label><input class="form-input" id="tf-name" value="' + escapeHtml((tag && tag.name) || '') + '"></div>' +
    '<div class="form-group"><label class="form-label">描述</label><input class="form-input" id="tf-desc" value="' + escapeHtml((tag && tag.description) || '') + '"></div>' +
    '<div class="form-group"><label class="form-label">颜色</label><div style="display:flex;gap:8px;flex-wrap:wrap">';
  for (var i = 0; i < colors.length; i++) {
    html += '<div style="width:28px;height:28px;border-radius:50%;cursor:pointer;background:' + colors[i] +
      ';box-shadow:' + (sel === colors[i] ? '0 0 0 3px var(--blue-6)' : '0 0 0 1px var(--gray-3)') + '" data-action="pick-color" data-color="' + colors[i] + '"></div>';
  }
  html += '</div><input type="hidden" id="tf-color" value="' + sel + '"></div>';
  html += '<div class="modal-actions"><button class="btn" data-action="close-modal">取消</button>' +
    '<button class="btn btn-primary" data-action="save-tag" data-id="' + (tag ? tag.id : '') + '">保存</button></div></div></div>';
  root.innerHTML = html;
}

ContentActions['pick-color'] = function (id, el) {
  $('#tf-color').value = el.dataset.color;
  $$('[data-action="pick-color"]').forEach(function (e) { e.style.boxShadow = '0 0 0 1px var(--gray-3)'; });
  el.style.boxShadow = '0 0 0 3px var(--blue-6)';
};

ContentActions['save-tag'] = function (id) {
  var name = $('#tf-name').value.trim();
  if (!name) { toast('请输入名称', 'error'); return; }
  var data = { name: name, description: $('#tf-desc').value, color: $('#tf-color').value };
  var promise = id ? API.updateTag(id, data) : API.createTag(data);
  promise.then(function () { toast(id ? '已更新' : '已创建'); $('#modal-root').innerHTML = ''; Router.resolve(); }).catch(function (e) { toast(e.message, 'error'); });
};

// ── Logs ──────────────────────────────────────────────

Pages.logs = {
  _page: 1,
  _filter: { operation: '', object_type: '' },

  render: function () {
    return '<div class="page-header"><h1>📝 活动日志</h1></div>' +
      '<div class="search-bar">' +
        '<select class="form-select filter-select" id="log-op"><option value="">全部操作</option><option value="create">创建</option><option value="update">更新</option><option value="delete">删除</option><option value="transition">变更</option><option value="delay">延期</option></select>' +
        '<select class="form-select filter-select" id="log-obj"><option value="">全部对象</option><option value="event">事件</option><option value="stage">阶段</option><option value="tag">标签</option></select>' +
      '</div>' +
      '<div id="logs-content"><div class="loading">加载中...</div></div>';
  },

  bind: function () {
    var self = this;
    var op = $('#log-op'), obj = $('#log-obj');
    op.value = self._filter.operation;
    obj.value = self._filter.object_type;
    op.onchange = function () { self._filter.operation = op.value; self._page = 1; self.load(); };
    obj.onchange = function () { self._filter.object_type = obj.value; self._page = 1; self.load(); };
    self.load();
  },

  load: function () {
    var self = this;
    var params = { page: self._page, page_size: 30 };
    if (self._filter.operation) params.operation = self._filter.operation;
    if (self._filter.object_type) params.object_type = self._filter.object_type;
    API.listLogs(params).then(function (res) {
      var logs, totalPages;
      if (Array.isArray(res)) { logs = res; totalPages = 1; }
      else { logs = (res && res.data) || []; totalPages = (res && res.total_pages) || 1; }
      self._totalPages = totalPages;
      var opColor = { create: '#52c41a', update: '#1677ff', delete: '#ff4d4f', transition: '#13c2c2', delay: '#faad14' };
      var opText = { create: '创建', update: '更新', delete: '删除', transition: '变更', delay: '延期' };
      var html = '';
      for (var i = 0; i < logs.length; i++) {
        var l = logs[i];
        var op = opText[l.operation] ? l.operation : 'update';
        var c = opColor[op] || '#868e96';
        html += '<div class="card" style="cursor:default;padding:10px 16px"><div style="display:flex;align-items:center;gap:8px;font-size:13px">' +
          '<span style="width:8px;height:8px;border-radius:50%;flex-shrink:0;background:' + c + '"></span>' +
          '<span style="font-weight:600;min-width:50px;color:' + c + '">' + escapeHtml(opText[op]) + '</span>' +
          '<span style="color:var(--gray-6);min-width:40px">' + escapeHtml(l.object_type || '') + '</span>' +
          (l.object_id ? '<span style="color:var(--gray-5)">#' + escapeHtml(String(l.object_id)) + '</span>' : '') +
          '<span style="flex:1;color:var(--gray-7);overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + escapeHtml(l.change_summary || '') + '</span>' +
          '<span style="color:var(--gray-5);font-size:12px;flex-shrink:0">' + escapeHtml(l.timestamp || '') + '</span>' +
        '</div></div>';
      }
      if (logs.length === 0) html += '<div class="empty">暂无日志</div>';
      if (totalPages > 1) {
        html += '<div class="pagination"><button ' + (self._page <= 1 ? 'disabled' : '') + ' data-action="log-prev">上一页</button>' +
          '<span class="current">' + self._page + ' / ' + totalPages + '</span>' +
          '<button ' + (self._page >= totalPages ? 'disabled' : '') + ' data-action="log-next">下一页</button></div>';
      }
      $('#logs-content').innerHTML = html;
    }).catch(function () { $('#logs-content').innerHTML = '<div class="empty">加载失败</div>'; });
  },
};

ContentActions['log-prev'] = function () { if (Pages.logs._page > 1) { Pages.logs._page--; Pages.logs.load(); } };
ContentActions['log-next'] = function () { if (Pages.logs._page < Pages.logs._totalPages) { Pages.logs._page++; Pages.logs.load(); } };

// ── Settings ──────────────────────────────────────────

Pages.settings = {
  render: function () {
    return '<div class="page-header"><h1>⚙️ 设置</h1></div>' +
      '<div id="settings-content"><div class="loading">加载中...</div></div>';
  },

  bind: function () {
    API.getConfig().then(function (data) {
      var f = flatten(data || {});
      var html = '<div class="card" style="cursor:default"><h3 style="font-size:15px;margin-bottom:16px">用户</h3>' +
        '<div class="form-group"><label class="form-label">用户名</label><input class="form-input" id="cfg-user-name" value="' + escapeHtml(f['user.name'] || '') + '"></div></div>' +
        '<div class="card" style="cursor:default;margin-top:12px"><h3 style="font-size:15px;margin-bottom:16px">显示</h3>' +
        '<div class="form-row"><div class="form-group"><label class="form-label">日期格式</label><input class="form-input" id="cfg-date-format" value="' + escapeHtml(f['display.date_format'] || '') + '"></div>' +
        '<div class="form-group"><label class="form-label">禁用颜色</label><label class="toggle"><input type="checkbox" id="cfg-no-color" ' + (f['display.no_color'] ? 'checked' : '') + '><span class="toggle-slider"></span></label></div></div></div>' +
        '<div class="card" style="cursor:default;margin-top:12px"><h3 style="font-size:15px;margin-bottom:16px">服务</h3>' +
        '<div class="form-row"><div class="form-group"><label class="form-label">HTTP 端口</label><input class="form-input" type="number" id="cfg-http-port" value="' + escapeHtml(String(f['daemon.http_port'] || '')) + '"></div>' +
        '<div class="form-group"><label class="form-label">HTTP 主机</label><input class="form-input" id="cfg-http-host" value="' + escapeHtml(f['daemon.http_host'] || '') + '"></div></div>' +
        '<div class="form-row"><div class="form-group"><label class="form-label">启用 HTTP</label><label class="toggle"><input type="checkbox" id="cfg-http-enabled" ' + (f['daemon.http_enabled'] ? 'checked' : '') + '><span class="toggle-slider"></span></label></div>' +
        '<div class="form-group"><label class="form-label">日志级别</label><select class="form-select" id="cfg-log-level"><option value="debug"' + (f['daemon.log_level'] === 'debug' ? ' selected' : '') + '>debug</option><option value="info"' + (f['daemon.log_level'] === 'info' ? ' selected' : '') + '>info</option><option value="warn"' + (f['daemon.log_level'] === 'warn' ? ' selected' : '') + '>warn</option><option value="error"' + (f['daemon.log_level'] === 'error' ? ' selected' : '') + '>error</option></select></div></div></div>' +
        '<div style="margin-top:20px;display:flex;justify-content:flex-end"><button class="btn btn-primary" data-action="save-settings">保存</button></div>';
      $('#settings-content').innerHTML = html;
    }).catch(function () { $('#settings-content').innerHTML = '<div class="empty">加载失败</div>'; });
  },
};

ContentActions['save-settings'] = function () {
  var data = {
    'user.name': $('#cfg-user-name').value,
    'display.date_format': $('#cfg-date-format').value,
    'display.no_color': $('#cfg-no-color').checked,
    'daemon.http_port': parseInt($('#cfg-http-port').value, 10) || undefined,
    'daemon.http_host': $('#cfg-http-host').value,
    'daemon.http_enabled': $('#cfg-http-enabled').checked,
    'daemon.log_level': $('#cfg-log-level').value,
  };
  API.updateConfig(data).then(function () { toast('配置已保存'); }).catch(function (e) { toast('保存失败: ' + e.message, 'error'); });
};

function flatten(obj, prefix) {
  prefix = prefix || '';
  var result = {};
  for (var key in obj) {
    if (!obj.hasOwnProperty(key)) continue;
    var full = prefix ? prefix + '.' + key : key;
    var val = obj[key];
    if (val && typeof val === 'object' && !Array.isArray(val)) {
      var nested = flatten(val, full);
      for (var k in nested) result[k] = nested[k];
    } else {
      result[full] = val;
    }
  }
  return result;
}
