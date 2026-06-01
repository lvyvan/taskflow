// TaskFlow App — 纯原生 JS 框架

// ── 全局状态 ──────────────────────────────────────────

var State = {
  page: 'today',
  params: {},
  inboxUnread: 0,
};

// ── 工具函数 ──────────────────────────────────────────

function $(sel, ctx) { return (ctx || document).querySelector(sel); }
function $$(sel, ctx) { return Array.from((ctx || document).querySelectorAll(sel)); }

var _escDiv;
function escapeHtml(s) {
  if (s == null) return '';
  return String(s).replace(/[&<>"']/g, function (c) {
    return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
  });
}

var STATUS_TEXT = {
  pending: '待开始', active: '进行中', paused: '已暂停',
  awaiting_completion: '待验收', completed: '已完成',
  jumped: '已跳转', abandoned: '已放弃',
};
var CATEGORY_TEXT = { work: '📝 工作', study: '📚 学习', exercise: '🏃 运动', life: '🏠 生活' };
var STAGE_STATUS_TEXT = { pending: '待开始', active: '进行中', completed: '已完成', skipped: '已跳过' };

function statusText(s) { return STATUS_TEXT[s] || s; }
function categoryText(c) { return CATEGORY_TEXT[c] || c; }
function stageStatusText(s) { return STAGE_STATUS_TEXT[s] || s; }

function priorityClass(e) {
  if (e.important && e.urgent) return 'priority-urgent';
  if (e.important) return 'priority-important';
  if (e.urgent) return 'priority-urgent';
  return 'priority-normal';
}

function priorityMark(e) {
  if (e.priority_marker) return e.priority_marker;
  if (e.important && e.urgent) return '[!!]';
  if (e.important) return '[!-]';
  if (e.urgent) return '[-!]';
  return '[-]';
}

function formatDate(d) {
  if (!d) return '—';
  return d.length > 10 ? d.substring(0, 10) : d;
}

// ── Toast ─────────────────────────────────────────────

function toast(msg, type) {
  type = type || 'success';
  var el = document.createElement('div');
  el.className = 'toast toast-' + type;
  el.textContent = msg;
  $('#toast-root').appendChild(el);
  setTimeout(function () { el.remove(); }, 3000);
}

// ── Confirm ───────────────────────────────────────────

function confirmDialog(message) {
  return new Promise(function (resolve) {
    var root = $('#modal-root');
    root.innerHTML =
      '<div class="modal-overlay">' +
        '<div class="modal">' +
          '<div class="modal-title">确认</div>' +
          '<div class="card-body" style="padding:0">' + escapeHtml(message) + '</div>' +
          '<div class="modal-actions">' +
            '<button class="btn" data-act="cancel">取消</button>' +
            '<button class="btn btn-primary" data-act="ok">确定</button>' +
          '</div>' +
        '</div>' +
      '</div>';
    root.onclick = function (e) {
      var act = e.target.dataset.act;
      if (act === 'ok') { resolve(true); root.innerHTML = ''; }
      else if (act === 'cancel' || e.target.classList.contains('modal-overlay')) { resolve(false); root.innerHTML = ''; }
    };
  });
}

function promptDialog(title, placeholder) {
  placeholder = placeholder || '';
  return new Promise(function (resolve) {
    var root = $('#modal-root');
    root.innerHTML =
      '<div class="modal-overlay">' +
        '<div class="modal">' +
          '<div class="modal-title">' + escapeHtml(title) + '</div>' +
          '<div class="form-group">' +
            '<textarea class="form-textarea" placeholder="' + escapeHtml(placeholder) + '" rows="3"></textarea>' +
          '</div>' +
          '<div class="modal-actions">' +
            '<button class="btn" data-act="cancel">取消</button>' +
            '<button class="btn btn-primary" data-act="ok">确定</button>' +
          '</div>' +
        '</div>' +
      '</div>';
    var textarea = $('textarea', root);
    textarea.focus();
    root.onclick = function (e) {
      var act = e.target.dataset.act;
      if (act === 'ok') { resolve(textarea.value); root.innerHTML = ''; }
      else if (act === 'cancel' || e.target.classList.contains('modal-overlay')) { resolve(null); root.innerHTML = ''; }
    };
  });
}

// ── 路由 ──────────────────────────────────────────────

var Router = {
  routes: {},

  add: function (pattern, pageName) {
    this.routes[pattern] = pageName;
  },

  navigate: function (hash) {
    location.hash = hash;
  },

  resolve: function () {
    var hash = location.hash.slice(1) || '/';
    for (var pattern in this.routes) {
      var regex = new RegExp('^' + pattern.replace(/:(\w+)/g, '(?<$1>[^/]+)') + '$');
      var m = hash.match(regex);
      if (m) {
        State.page = this.routes[pattern];
        State.params = m.groups || {};
        this.render();
        return;
      }
    }
    State.page = 'today';
    State.params = {};
    history.replaceState(null, '', '#/');
    this.render();
  },

  render: function () {
    this.updateNav();
    var page = Pages[State.page];
    if (!page) {
      $('#content').innerHTML = '<div class="empty">页面不存在</div>';
      return;
    }
    $('#content').innerHTML = page.render();
    if (page.bind) page.bind();
    refreshBadge();
  },

  updateNav: function () {
    var items = [
      { page: 'today', icon: '📅', label: '今日视图', hash: '#/' },
      { page: 'events', icon: '📋', label: '事件', hash: '#/events' },
      { page: 'quadrant', icon: '📊', label: '四象限', hash: '#/quadrant' },
      { page: 'progress', icon: '📈', label: '进度', hash: '#/progress' },
      { page: 'inbox', icon: '✉️', label: '站内信', hash: '#/inbox' },
      { page: 'tags', icon: '🏷️', label: '标签', hash: '#/tags' },
      { page: 'logs', icon: '📝', label: '日志', hash: '#/logs' },
      { page: 'settings', icon: '⚙️', label: '设置', hash: '#/settings' },
    ];
    var html = '';
    for (var i = 0; i < items.length; i++) {
      var it = items[i];
      var active = State.page === it.page ? ' active' : '';
      var badge = '';
      if (it.page === 'inbox' && State.inboxUnread > 0) {
        badge = '<span class="badge">' + State.inboxUnread + '</span>';
      }
      html += '<a class="nav-item' + active + '" href="' + it.hash + '" title="' + it.label + '">' + it.icon + badge + '</a>';
      if (i === 3) html += '<div class="nav-spacer"></div>';
    }
    $('#nav').innerHTML = html;
  },

  start: function () {
    var self = this;
    window.addEventListener('hashchange', function () { self.resolve(); });
    this.resolve();
  },
};

// ── Badge 刷新 ────────────────────────────────────────

function refreshBadge() {
  API.listInbox({ unread: 'true', page: 1, page_size: 1 }).then(function (res) {
    State.inboxUnread = (res && res.total) || 0;
    Router.updateNav();
  }).catch(function () {});
}

// ── 事件委托 ──────────────────────────────────────────

function handleAction(e) {
  var target = e.target.closest('[data-action]');
  if (!target) return;
  var action = target.dataset.action;
  var id = target.dataset.id;
  if (action && ContentActions[action]) {
    ContentActions[action](id, target, e);
  }
}

$('#content').addEventListener('click', handleAction);
$('#modal-root').addEventListener('click', handleAction);


// ── 注册路由 ──────────────────────────────────────────

Router.add('/', 'today');
Router.add('/events', 'events');
Router.add('/events/:id', 'eventDetail');
Router.add('/quadrant', 'quadrant');
Router.add('/progress', 'progress');
Router.add('/inbox', 'inbox');
Router.add('/tags', 'tags');
Router.add('/logs', 'logs');
Router.add('/settings', 'settings');

// ── 启动 ──────────────────────────────────────────────

document.addEventListener('DOMContentLoaded', function () {
  Router.start();
});
