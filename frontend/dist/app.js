"use strict";

(function () {
  // ---------- Wails 绑定与事件封装 ----------
  const App = () => window.go.main.App;

  function onEvent(name, cb) {
    if (!window.runtime) return;
    try {
      if (typeof window.runtime.EventsOn === "function") {
        window.runtime.EventsOn(name, cb);
      } else if (typeof window.runtime.EventsOnMultiple === "function") {
        window.runtime.EventsOnMultiple(name, cb, -1);
      }
    } catch (e) {
      console.error("register event failed", name, e);
    }
  }

  // ---------- 状态 ----------
  const state = {
    network: { name: "", tunnelCidr: "", servers: [], clients: [] },
    statuses: {},
    issues: [],
    selectedServerId: null,
    selectedClientId: null,
    localStatus: null,
    busy: false,
    update: null,
  };

  // ---------- DOM ----------
  const $ = (id) => document.getElementById(id);
  const el = {
    quickTitle: $("quickTitle"),
    quickHint: $("quickHint"),
    btnCheckStatus: $("btnCheckStatus"),
    btnApplyAll: $("btnApplyAll"),
    btnAddServer: $("btnAddServer"),
    progressBar: $("progressBar"),
    progressFill: $("progressFill"),
    netNameInput: $("netNameInput"),
    tunnelCidrInput: $("tunnelCidrInput"),
    btnSaveMeta: $("btnSaveMeta"),
    serverCount: $("serverCount"),
    onlineCount: $("onlineCount"),
    validationBar: $("validationBar"),
    srvTable: $("srvTable"),
    srvRows: $("srvRows"),
    srvEmpty: $("srvEmpty"),
    detailCard: $("detailCard"),
    detailTitle: $("detailTitle"),
    detailGrid: $("detailGrid"),
    detailLog: $("detailLog"),
    btnPing: $("btnPing"),
    pingInput: $("pingInput"),
    btnPreviewCfg: $("btnPreviewCfg"),
    localStatusText: $("localStatusText"),
    localHint: $("localHint"),
    btnLocalConnect: $("btnLocalConnect"),
    btnLocalDisconnect: $("btnLocalDisconnect"),
    clientList: $("clientList"),
    btnAddClient: $("btnAddClient"),
    statusText: $("statusText"),
    versionText: $("versionText"),
    btnCheckUpdate: $("btnCheckUpdate"),
    updateMask: $("updateMask"),
    updateBody: $("updateBody"),
    updateNotes: $("updateNotes"),
    updateProgress: $("updateProgress"),
    updateProgressFill: $("updateProgressFill"),
    updateRelease: $("updateRelease"),
    updateClose: $("updateClose"),
    updateAction: $("updateAction"),
    // 通用弹窗
    modalMask: $("modalMask"),
    modalTitle: $("modalTitle"),
    modalBody: $("modalBody"),
    modalTextarea: $("modalTextarea"),
    modalCopy: $("modalCopy"),
    modalOk: $("modalOk"),
    // 编辑弹窗
    editMask: $("editMask"),
    editTitle: $("editTitle"),
    fName: $("fName"),
    fRole: $("fRole"),
    fOS: $("fOS"),
    fLocal: $("fLocal"),
    fHost: $("fHost"),
    fPort: $("fPort"),
    fUser: $("fUser"),
    fPass: $("fPass"),
    fKey: $("fKey"),
    fSudo: $("fSudo"),
    fWGPort: $("fWGPort"),
    fTunnel: $("fTunnel"),
    fMTU: $("fMTU"),
    fLANs: $("fLANs"),
    fIface: $("fIface"),
    fProbe: $("fProbe"),
    fSNAT: $("fSNAT"),
    editCancel: $("editCancel"),
    editSave: $("editSave"),
    // 凭据弹窗
    credMask: $("credMask"),
    credForm: $("credForm"),
    credCancel: $("credCancel"),
    credOk: $("credOk"),
    // 应用弹窗
    applyMask: $("applyMask"),
    applyTitle: $("applyTitle"),
    applyBody: $("applyBody"),
    applyClose: $("applyClose"),
    // 客户端弹窗
    clientMask: $("clientMask"),
    clientTitle: $("clientTitle"),
    cfName: $("cfName"),
    cfTunnel: $("cfTunnel"),
    clientCancel: $("clientCancel"),
    clientSave: $("clientSave"),
  };

  let editingServerId = null;
  let editingClientId = null;
  let applyLogs = {}; // serverId -> {step: {state, message, log}}
  let applyStates = {}; // serverId -> "running" | "ok" | "failed"
  let applyServerIds = [];
  let applyRunning = false;
  let credResolver = null;
  let pendingApplyOpts = { passwords: {} };

  // ---------- 工具 ----------
  function setStatus(text) {
    el.statusText.textContent = text;
  }

  function escapeHtml(s) {
    return String(s === null || s === undefined ? "" : s)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function showProgress(percent, text) {
    el.progressBar.hidden = false;
    const p = Math.max(0, Math.min(100, Number(percent) || 0));
    el.progressFill.style.width = p + "%";
    if (text !== undefined && text !== null) setStatus(text);
  }

  function hideProgress() {
    el.progressBar.hidden = true;
    el.progressFill.style.width = "0%";
  }

  function showModal(message, title, isError) {
    el.modalTitle.textContent = title || (isError ? "错误" : "提示");
    el.modalBody.hidden = false;
    el.modalBody.textContent = message;
    el.modalTextarea.hidden = true;
    el.modalCopy.hidden = true;
    el.modalMask.hidden = false;
    el.modalOk.focus();
  }

  function showTextModal(title, text) {
    el.modalTitle.textContent = title;
    el.modalBody.hidden = true;
    el.modalTextarea.hidden = false;
    el.modalTextarea.value = text;
    el.modalCopy.hidden = false;
    el.modalMask.hidden = false;
    el.modalOk.focus();
  }

  function hideModal() {
    el.modalMask.hidden = true;
  }

  function setBusy(busy) {
    state.busy = busy;
    el.btnCheckStatus.disabled = busy;
    el.btnApplyAll.disabled = busy;
    el.btnAddServer.disabled = busy;
    el.btnSaveMeta.disabled = busy;
    el.btnAddClient.disabled = busy;
    el.btnPing.disabled = busy;
    el.btnPreviewCfg.disabled = busy;
    el.btnLocalConnect.disabled = busy;
    el.btnLocalDisconnect.disabled = busy;
    for (const btn of el.srvRows.querySelectorAll("button")) btn.disabled = busy;
  }

  async function runBusy(action) {
    setBusy(true);
    try {
      await action();
    } catch (err) {
      const msg = (err && err.message) || String(err);
      setStatus("错误: " + msg);
      showModal(msg, "错误", true);
    } finally {
      hideProgress();
      setBusy(false);
      renderLocal();
    }
  }

  function applyState(payload) {
    if (!payload) return;
    state.network = payload.network || { name: "", tunnelCidr: "", servers: [], clients: [] };
    state.statuses = {};
    for (const st of payload.statuses || []) state.statuses[st.serverId] = st;
    state.issues = payload.issues || [];
    renderAll();
  }

  async function refreshState() {
    try {
      const st = await App().GetState();
      applyState(st);
    } catch (e) {
      console.error(e);
      setStatus("获取状态失败: " + ((e && e.message) || e));
    }
  }

  // ---------- 检查更新 / 自动更新 ----------
  function openExternal(url) {
    if (!url) return;
    try {
      if (window.runtime && typeof window.runtime.BrowserOpenURL === "function") {
        window.runtime.BrowserOpenURL(url);
        return;
      }
    } catch (e) {
      // 回退到 window.open
    }
    window.open(url, "_blank");
  }

  function applyUpdateState(s) {
    if (!s) return;
    state.update = s;
    if (s.current_version) el.versionText.textContent = "v" + s.current_version;
    el.btnCheckUpdate.textContent = s.has_update ? "发现新版本 v" + s.latest_version : "检查更新";
    el.btnCheckUpdate.disabled = !!(s.checking || s.downloading);
    if (!el.updateMask.hidden) renderUpdateModal();
  }

  function renderUpdateModal() {
    const s = state.update;
    if (!s) return;
    const lines = [];
    lines.push("当前版本 v" + (s.current_version || "-"));
    if (s.checking) lines.push("正在获取最新版本信息…");
    else if (s.error) lines.push("检查更新失败: " + s.error);
    else if (s.has_update) {
      lines.push("发现新版本 v" + s.latest_version + (s.published_at ? "（" + s.published_at + "）" : ""));
      lines.push("下载完成后按 latest.json 的 SHA-256 校验，再替换并重启；失败会自动回滚。");
    } else if (s.checked_at) lines.push("当前已是最新版本");
    else lines.push("从 GitHub Releases 检查新版本");
    if (s.downloading) lines.push("正在下载更新…");
    else if (s.downloaded) lines.push("更新包已下载并通过 SHA-256 校验");
    el.updateBody.textContent = lines.join("\n");

    if (s.has_update && s.notes) {
      el.updateNotes.hidden = false;
      el.updateNotes.textContent = s.notes;
    } else {
      el.updateNotes.hidden = true;
      el.updateNotes.textContent = "";
    }

    if (s.downloading) {
      el.updateProgress.hidden = false;
      const pct = Math.max(0, Math.min(100, Number(s.progress) || 0));
      el.updateProgressFill.style.width = pct + "%";
    } else {
      el.updateProgress.hidden = true;
      el.updateProgressFill.style.width = "0%";
    }

    el.updateRelease.hidden = !s.has_update;
    if (s.downloading) {
      el.updateAction.hidden = false;
      el.updateAction.disabled = true;
      el.updateAction.textContent = "下载中…";
    } else if (s.has_update && s.downloaded) {
      el.updateAction.hidden = false;
      el.updateAction.disabled = false;
      el.updateAction.textContent = "重启并安装";
    } else if (s.has_update) {
      el.updateAction.hidden = false;
      el.updateAction.disabled = false;
      el.updateAction.textContent = "下载更新";
    } else {
      el.updateAction.hidden = true;
    }
    el.updateClose.disabled = !!s.downloading;
  }

  async function refreshUpdateState() {
    try {
      const us = await App().GetUpdateState();
      applyUpdateState(us);
    } catch (e) {
      console.error("get update state failed", e);
    }
  }

  // ---------- 渲染：顶部 ----------
  function renderHeader() {
    const servers = state.network.servers || [];
    const hub = servers.find((s) => s.role === "hub");
    el.quickTitle.textContent = "组网：" + (state.network.name || "未命名");
    el.quickHint.textContent =
      "隧道网段 " + (state.network.tunnelCidr || "-") + " · " +
      (hub ? "Hub " + hub.name + " (" + hub.sshHost + ")" : "尚未设置 Hub") +
      " · " + servers.length + " 台服务器";
    el.serverCount.textContent = "服务器：" + servers.length;
    const online = servers.filter((s) => (state.statuses[s.id] || {}).online).length;
    el.onlineCount.textContent = "在线：" + online;
  }

  function renderValidation() {
    const issues = state.issues || [];
    const servers = state.network.servers || [];
    // 空组网时只提示如何开始，不显示“必须有 Hub”之类的错误
    if (servers.length === 0) {
      el.validationBar.hidden = true;
      return;
    }
    const filtered = issues.filter((i) => i.level === "error" || i.level === "warning");
    if (!filtered.length) {
      el.validationBar.hidden = true;
      return;
    }
    el.validationBar.hidden = false;
    const hasError = filtered.some((i) => i.level === "error");
    el.validationBar.className = "validation-bar " + (hasError ? "has-error" : "has-warning");
    el.validationBar.innerHTML = filtered
      .map((i) => '<div class="issue" title="' + escapeHtml(i.message) + '"><span class="tag">' +
        (i.level === "error" ? "错误" : "提示") + '</span>' + escapeHtml(i.message) + "</div>")
      .join("");
  }

  // ---------- 渲染：服务器列表 ----------
  function statusInfo(server) {
    const st = state.statuses[server.id];
    if (!st || !st.checkedAt) return { cls: "unknown", text: "未检查", dot: "unknown" };
    if (st.online) {
      const age = st.handshakeAgeSec;
      return { cls: "online", text: age >= 0 ? "在线 · " + age + "s 前握手" : "在线", dot: "online" };
    }
    if (!st.sshAvailable) return { cls: "offline", text: "SSH 不可达", dot: "offline" };
    if (!st.wgUp) return { cls: "offline", text: "隧道未启动", dot: "offline" };
    return { cls: "offline", text: "离线（无握手）", dot: "offline" };
  }

  function renderServers() {
    const servers = state.network.servers || [];
    el.srvEmpty.hidden = servers.length > 0;
    el.srvTable.hidden = servers.length === 0;
    el.srvRows.innerHTML = "";

    servers.forEach((s, idx) => {
      const si = statusInfo(s);
      const tr = document.createElement("tr");
      if (s.id === state.selectedServerId) tr.classList.add("selected");
      tr.dataset.id = s.id;
      const lanText = (s.lans || []).join(", ") || "-";
      const sshText = s.local ? "本机节点" : s.sshUser + "@" + s.sshHost + (s.sshPort && s.sshPort !== 22 ? ":" + s.sshPort : "");
      tr.innerHTML =
        '<td class="cell-index">' + (idx + 1) + "</td>" +
        '<td class="cell-name" title="' + escapeHtml(s.name) + '">' + escapeHtml(s.name) + "</td>" +
        '<td class="cell-role"><span class="role-badge role-' + escapeHtml(s.role || s.role) + '">' +
        ((s.role || s.role) === "hub" ? "Hub" : "Spoke") + "</span></td>" +
        '<td title="' + escapeHtml(s.sshHost) + '">' + escapeHtml(s.sshHost) + "</td>" +
        '<td>' + escapeHtml(s.tunnelIp || "-") + "</td>" +
        '<td title="' + escapeHtml(lanText) + '">' + escapeHtml(lanText) + "</td>" +
        '<td title="' + escapeHtml(sshText) + '">' + (s.local ? "本机" : (s.sshPassword || s.sshKeyPath ? "已配置" : "缺认证")) + "</td>" +
        '<td class="cell-status"><span class="dot ' + si.dot + '"></span><span class="status-text ' + si.cls + '">' +
        escapeHtml(si.text) + "</span></td>" +
        '<td class="cell-actions">' +
        '<button class="btn btn-light" data-act="apply">应用</button>' +
        '<button class="btn btn-light" data-act="edit">编辑</button>' +
        '<button class="btn btn-danger" data-act="delete">删除</button>' +
        "</td>";
      el.srvRows.appendChild(tr);
    });
  }

  // ---------- 渲染：详情 ----------
  function selectedServer() {
    return (state.network.servers || []).find((s) => s.id === state.selectedServerId) || null;
  }

  function renderDetail() {
    const s = selectedServer();
    if (!s) {
      el.detailCard.hidden = true;
      return;
    }
    el.detailCard.hidden = false;
    el.detailTitle.textContent = "详情 · " + s.name + "（" + (s.role === "hub" ? "Hub" : "Spoke") + "）";
    const st = state.statuses[s.id] || {};
    const kv = (k, v) => '<div class="kv" title="' + escapeHtml(v) + '"><b>' + escapeHtml(k) + "</b>" + escapeHtml(v || "-") + "</div>";
    const mirrors = "mtu " + (s.mtu || 1420) + " · port " + (s.wgPort || 51820) +
      (s.local ? " · 本机 Windows" : (s.os === "windows" ? " · Windows" : " · Linux")) +
      (s.snat ? " · SNAT " + (s.lanInterface || "自动网卡") : " · 无 SNAT") +
      (s.probeIp ? " · 探针 " + s.probeIp : "");
    el.detailGrid.innerHTML = [
      kv("状态", st.checkedAt ? (st.online ? "在线" : "离线") : "未检查"),
      kv("最近握手", st.latestHandshake || "-"),
      kv("握手距今", st.handshakeAgeSec >= 0 ? st.handshakeAgeSec + " 秒" : "-"),
      kv("Peer 数", st.peerCount !== undefined ? String(st.peerCount) : "-"),
      kv("接收", st.rx !== undefined ? formatBytes(st.rx) : "-"),
      kv("发送", st.tx !== undefined ? formatBytes(st.tx) : "-"),
      kv("探针 Ping", st.pingOk ? st.pingRttMs + " ms" : (s.probeIp ? "不通" : "未设置")),
      kv("SSH", s.sshUser + "@" + s.sshHost + ":" + (s.sshPort || 22)),
      kv("内网网段", (s.lans || []).join(", ") || "-"),
      kv("WireGuard", mirrors),
      kv("错误", st.lastError || "-"),
      kv("检查时间", st.checkedAt || "-"),
    ].join("");
  }

  function formatBytes(n) {
    if (n === null || n === undefined) return "-";
    if (n < 1024) return n + " B";
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + " KB";
    if (n < 1024 * 1024 * 1024) return (n / 1024 / 1024).toFixed(1) + " MB";
    return (n / 1024 / 1024 / 1024).toFixed(2) + " GB";
  }

  // ---------- 渲染：客户端 ----------
  function renderClients() {
    const clients = state.network.clients || [];
    el.clientList.innerHTML = "";
    for (const c of clients) {
      const item = document.createElement("div");
      item.className = "client-item";
      item.innerHTML =
        '<span class="cname">' + escapeHtml(c.name) + "</span>" +
        (c.local ? '<span class="local-tag">本机</span>' : "") +
        '<span class="cip">' + escapeHtml(c.tunnelIp || "-") + "</span>" +
        '<button class="btn btn-light btn-small" data-act="export">导出 .conf</button>' +
        '<button class="btn btn-danger btn-small" data-act="delete">删除</button>';
      item.dataset.id = c.id || c.id;
      el.clientList.appendChild(item);
    }
  }

  function renderLocal() {
    const st = state.localStatus;
    const localClient = (state.network.clients || []).find((c) => c.local);
    let text = "检测中...";
    if (st) {
      if (!st.installed) text = "未安装 WireGuard for Windows";
      else if (st.connected) {
        text = "已连接";
        if (st.tunnelIp) text += " · " + st.tunnelIp;
        if (st.interfaceUp) text += " · 网卡就绪";
        if (st.handshake && st.handshakeAgeSec >= 0) text += " · 握手 " + st.handshakeAgeSec + "s 前";
      } else text = "未连接";
      if (st.lastError) text += " · " + st.lastError;
    }
    el.localStatusText.textContent = text;
    el.localStatusText.className = "local-status" + (st && st.connected ? " connected" : "");
    el.btnLocalConnect.disabled = state.busy || !!(st && st.connected);
    el.btnLocalDisconnect.disabled = state.busy || !(st && st.connected);
    let hint = "";
    if (localClient) {
      hint = "本机客户端：" + localClient.name + " · 隧道 IP " + (localClient.tunnelIp || "-") +
        "。新增本机客户端后，请先对 Hub 点击「应用」下发包含该 peer 的配置，再点击「一键接入」。";
    } else {
      hint = "点击「一键接入」会自动创建本机客户端（自动分配隧道 IP 与密钥）。首次使用需先安装 WireGuard for Windows，并对 Hub 应用包含该 peer 的配置。";
    }
    if (st && !st.installed) {
      hint += " 当前未检测到 WireGuard for Windows，请安装：https://www.wireguard.com/install/";
    }
    el.localHint.textContent = hint;
  }

  async function refreshLocalStatus() {
    try {
      state.localStatus = await App().GetLocalStatus();
    } catch (e) {
      console.error(e);
    }
    renderLocal();
  }

  function renderAll() {
    renderHeader();
    renderValidation();
    renderServers();
    renderDetail();
    renderLocal();
    renderClients();
    if (el.netNameInput.value !== (state.network.name || "")) el.netNameInput.value = state.network.name || "";
    if (el.tunnelCidrInput.value !== (state.network.tunnelCidr || "")) el.tunnelCidrInput.value = state.network.tunnelCidr || "";
  }

  // ---------- 服务器编辑弹窗 ----------
  function openServerEdit(server) {
    editingServerId = server ? server.id : null;
    el.editTitle.textContent = server ? "编辑服务器 · " + server.name : "添加服务器";
    const s = server || {
      name: "", role: "spoke", os: "linux", local: false, sshHost: "", sshPort: 22, sshUser: "root", sshPassword: "",
      sshKeyPath: "", sudoPassword: "", wgPort: 51820, tunnelIp: "", mtu: 1420,
      lans: [], lanInterface: "", probeIp: "", snat: false,
    };
    el.fName.value = s.name || "";
    el.fRole.value = s.role || "spoke";
    el.fOS.value = s.os === "windows" ? "windows" : "linux";
    el.fLocal.checked = !!s.local;
    el.fHost.value = s.sshHost || "";
    el.fPort.value = s.sshPort || 22;
    el.fUser.value = s.sshUser || "root";
    el.fPass.value = s.sshPassword || "";
    el.fKey.value = s.sshKeyPath || "";
    el.fSudo.value = s.sudoPassword || "";
    el.fWGPort.value = s.wgPort || 51820;
    el.fTunnel.value = s.tunnelIp || "";
    el.fMTU.value = s.mtu || 1420;
    el.fLANs.value = (s.lans || []).join(", ");
    el.fIface.value = s.lanInterface || "";
    el.fProbe.value = s.probeIp || "";
    el.fSNAT.checked = !!s.snat;
    syncLocalServerFields();
    el.editMask.hidden = false;
    setTimeout(() => el.fName.focus(), 0);
  }

  function syncLocalServerFields() {
    const local = el.fLocal.checked;
    if (local) el.fOS.value = "windows";
    for (const inp of [el.fPort, el.fUser, el.fPass, el.fKey, el.fSudo, el.fOS]) {
      inp.disabled = local;
    }
    el.fHost.placeholder = local ? "公网 IP 或域名（作为 Hub 时必填，供对端连接）" : "公网 IP 或域名";
  }

  function readServerForm() {
    const local = el.fLocal.checked;
    return {
      id: editingServerId || "",
      name: el.fName.value.trim(),
      role: el.fRole.value,
      os: local ? "windows" : el.fOS.value,
      local: local,
      sshHost: el.fHost.value.trim(),
      sshPort: parseInt(el.fPort.value, 10) || 22,
      sshUser: el.fUser.value.trim(),
      sshPassword: el.fPass.value,
      sshKeyPath: el.fKey.value.trim(),
      sudoPassword: el.fSudo.value,
      wgPort: parseInt(el.fWGPort.value, 10) || 51820,
      tunnelIp: el.fTunnel.value.trim(),
      mtu: parseInt(el.fMTU.value, 10) || 1420,
      lans: el.fLANs.value.split(/[,，;；\n]/).map((x) => x.trim()).filter(Boolean),
      lanInterface: el.fIface.value.trim(),
      probeIp: el.fProbe.value.trim(),
      snat: el.fSNAT.checked,
    };
  }

  async function saveServerEdit() {
    const draft = readServerForm();
    if (!draft.name || (!draft.local && (!draft.sshHost || !draft.sshUser)) || (draft.local && draft.role === "hub" && !draft.sshHost)) {
      showModal("请填写名称；非本机节点还需填写 SSH 地址与 SSH 用户，本机节点作为 Hub 时需填写公网地址。", "提示");
      return;
    }
    try {
      const st = await App().SaveServer(draft);
      el.editMask.hidden = true;
      applyState(st);
      setStatus("已保存服务器 " + draft.name);
    } catch (e) {
      showModal((e && e.message) || String(e), "保存失败", true);
    }
  }

  // ---------- 凭据弹窗 ----------
  function askCredentials(servers) {
    return new Promise((resolve) => {
      credResolver = resolve;
      el.credForm.innerHTML = "";
      for (const s of servers) {
        const row = document.createElement("div");
        row.className = "cred-row";
        row.innerHTML =
          '<span class="cred-name">' + escapeHtml(s.name) + "</span>" +
          '<span class="cred-host">' + escapeHtml(s.sshHost) + "</span>" +
          '<input class="input" type="password" data-id="' + escapeHtml(s.id) + '" placeholder="SSH 密码" />';
        el.credForm.appendChild(row);
      }
      el.credMask.hidden = false;
      const first = el.credForm.querySelector("input");
      if (first) setTimeout(() => first.focus(), 0);
    });
  }

  function collectCreds() {
    const passwords = {};
    for (const inp of el.credForm.querySelectorAll("input")) {
      if (inp.value) passwords[inp.dataset.id] = inp.value;
    }
    return passwords;
  }

  async function ensureCredentials(servers) {
    const need = servers.filter((s) => !s.local && !s.sshPassword && !s.sshKeyPath);
    if (!need.length) return true;
    return await new Promise((resolve) => {
      askCredentials(need).then((passwords) => {
        if (passwords === null) {
          resolve(false);
          return;
        }
        pendingApplyOpts = { passwords };
        resolve(true);
      });
    });
  }

  // ---------- 应用进度弹窗 ----------
  function buildApplyModal(serverIds) {
    applyServerIds = serverIds.slice();
    applyLogs = {};
    applyStates = {};
    el.applyBody.innerHTML = "";
    el.applyClose.disabled = true;
    for (const id of applyServerIds) {
      const s = findServer(id);
      const box = document.createElement("div");
      box.className = "apply-server";
      box.dataset.id = id;
      box.innerHTML =
        '<div class="apply-server-head">' +
        '<span>' + escapeHtml(s ? s.name : id) + "</span>" +
        '<span class="role-badge role-' + escapeHtml((s && s.role) || "") + '">' + (s && s.role === "hub" ? "Hub" : "Spoke") + "</span>" +
        '<span class="res running" data-res>等待中...</span>' +
        "</div>" +
        '<div class="apply-steps" data-steps></div>' +
        '<div class="apply-log" data-log hidden></div>';
      el.applyBody.appendChild(box);
    }
    el.applyMask.hidden = false;
  }

  function findServer(id) {
    return (state.network.servers || []).find((s) => s.id === id || s.id === id) || null;
  }

  function applyStepEvent(ev) {
    if (!ev || !ev.serverId) return;
    if (!applyServerIds.includes(ev.serverId)) return;
    const box = el.applyBody.querySelector('.apply-server[data-id="' + ev.serverId + '"]');
    if (!box) return;
    const logs = applyLogs[ev.serverId] || (applyLogs[ev.serverId] = {});
    const prev = logs[ev.step] || {};
    logs[ev.step] = {
      state: ev.state,
      message: ev.message || prev.message,
      log: ev.log !== undefined && ev.log !== "" ? ev.log : prev.log,
    };
    applyStates[ev.serverId] = ev.state === "failed" ? "failed" : "running";
    renderApplyServer(box, ev.serverId);
  }

  function renderApplyServer(box, serverId) {
    const logs = applyLogs[serverId] || {};
    const order = ["ssh", "detect", "install", "sysctl", "config", "up", "firewall", "verify"];
    const titles = {
      ssh: "SSH", detect: "检测", install: "安装", sysctl: "转发",
      config: "配置", up: "启动", firewall: "防火墙", verify: "验证",
    };
    const stepsEl = box.querySelector("[data-steps]");
    let html = "";
    for (const k of order) {
      const st = logs[k];
      if (!st) continue;
      const label = titles[k] + (st.state === "failed" ? " ✕" : st.state === "ok" ? " ✓" : st.state === "skipped" ? " –" : " …");
      html += '<span class="step-chip ' + st.state + '" title="' + escapeHtml(st.message || "") + '">' + label + "</span>";
    }
    stepsEl.innerHTML = html;

    let logText = "";
    for (const k of order) {
      const st = logs[k];
      if (!st) continue;
      if (st.message) logText += "[" + titles[k] + "] " + st.message + "\n";
      if (st.log && (st.state === "failed" || st.state === "running" || st.state === "ok")) {
        const lg = String(st.log).trim();
        if (lg) logText += lg + "\n";
      }
    }
    const logEl = box.querySelector("[data-log]");
    if (logText) {
      logEl.hidden = false;
      logEl.textContent = logText;
      logEl.scrollTop = logEl.scrollHeight;
    }

    const resEl = box.querySelector("[data-res]");
    const state = applyStates[serverId];
    if (state === "failed") {
      resEl.className = "res failed";
      resEl.textContent = "失败";
    } else if (state === "ok") {
      resEl.className = "res ok";
      resEl.textContent = "成功";
    } else if (logs && Object.keys(logs).length) {
      resEl.className = "res running";
      resEl.textContent = "执行中...";
    }
  }

  function markApplyResult(serverId, ok, errMsg) {
    applyStates[serverId] = ok ? "ok" : "failed";
    const box = el.applyBody.querySelector('.apply-server[data-id="' + serverId + '"]');
    if (!box) return;
    if (!ok && errMsg) {
      const logs = applyLogs[serverId] || (applyLogs[serverId] = {});
      const keys = Object.keys(logs);
      const lastKey = keys[keys.length - 1] || "ssh";
      logs[lastKey] = { state: "failed", message: logs[lastKey] ? logs[lastKey].message : "失败", log: errMsg };
    }
    renderApplyServer(box, serverId);
  }

  // ---------- 事件绑定 ----------
  el.btnAddServer.addEventListener("click", () => openServerEdit(null));
  el.fLocal.addEventListener("change", syncLocalServerFields);
  el.editCancel.addEventListener("click", () => (el.editMask.hidden = true));
  el.editSave.addEventListener("click", saveServerEdit);
  el.editMask.addEventListener("click", (e) => {
    if (e.target === el.editMask) el.editMask.hidden = true;
  });

  el.btnSaveMeta.addEventListener("click", async () => {
    await runBusy(async () => {
      const st = await App().SaveNetworkMeta(el.netNameInput.value.trim(), el.tunnelCidrInput.value.trim());
      applyState(st);
      setStatus("组网设置已保存");
    });
  });

  el.srvRows.addEventListener("click", async (e) => {
    const tr = e.target.closest("tr");
    if (!tr) return;
    const id = tr.dataset.id;
    const btn = e.target.closest("button");
    if (!btn) {
      state.selectedServerId = id;
      renderServers();
      renderDetail();
      return;
    }
    const act = btn.dataset.act;
    const server = findServer(id);
    if (act === "edit") {
      state.selectedServerId = id;
      renderServers();
      renderDetail();
      openServerEdit(server);
    } else if (act === "delete") {
      if (!confirm("确定删除服务器 " + (server ? server.name : "") + "？")) return;
      await runBusy(async () => {
        const st = await App().DeleteServer(id);
        if (state.selectedServerId === id) state.selectedServerId = null;
        applyState(st);
        setStatus("已删除服务器");
      });
    } else if (act === "apply") {
      pendingApplyOpts = { passwords: {} };
      const ok = await ensureCredentials([server]);
      if (!ok) return;
      await doApplyOne(id);
    }
  });

  async function doApply(ids) {
    await runBusy(async () => {
      buildApplyModal(ids);
      applyRunning = true;
      try {
        const opts = pendingApplyOpts || { passwords: {} };
        const results = await App().ApplyAll(opts);
        for (const r of results || []) {
          markApplyResult(r.serverId, r.ok, r.error);
        }
        const failed = (results || []).filter((r) => !r.ok).length;
        setStatus(failed ? ("应用完成 · " + failed + " 台失败，详见日志") : "应用完成 · 全部成功");
      } catch (e) {
        // 整体失败（如校验未通过）：把错误展示在弹窗里
        showModal((e && e.message) || String(e), "应用失败", true);
        el.applyMask.hidden = true;
      } finally {
        applyRunning = false;
        el.applyClose.disabled = false;
        hideProgress();
      }
    });
  }

  el.applyClose.addEventListener("click", async () => {
    el.applyMask.hidden = true;
    await refreshState();
    setStatus("应用完成 · 可点击「检查状态」查看握手情况");
  });

  // 单台应用：调用 ApplyServer 并手工驱动弹窗
  async function doApplyOne(id) {
    await runBusy(async () => {
      buildApplyModal([id]);
      try {
        await App().ApplyServer(id, pendingApplyOpts || { passwords: {} });
        markApplyResult(id, true);
        setStatus("应用完成 · 成功");
      } catch (e) {
        markApplyResult(id, false, (e && e.message) || String(e));
        setStatus("应用失败: " + ((e && e.message) || e));
      } finally {
        el.applyClose.disabled = false;
      }
    });
  }

  el.btnApplyAll.addEventListener("click", async () => {
    const servers = state.network.servers || [];
    if (!servers.length) {
      showModal("请先添加服务器。", "提示");
      return;
    }
    const hasError = (state.issues || []).some((i) => i.level === "error");
    if (hasError) {
      showModal("当前配置存在校验错误，请先修正校验条中的问题。", "提示");
      return;
    }
    const hubFirst = servers.slice().sort((a, b) => (a.role === "hub" ? -1 : 0) - (b.role === "hub" ? -1 : 0));
    pendingApplyOpts = { passwords: {} };
    const ok = await ensureCredentials(hubFirst);
    if (!ok) return;
    await doApply(hubFirst.map((s) => s.id));
  });

  el.btnCheckStatus.addEventListener("click", async () => {
    const servers = state.network.servers || [];
    if (!servers.length) {
      showModal("请先添加服务器。", "提示");
      return;
    }
    pendingApplyOpts = { passwords: {} };
    const ok = await ensureCredentials(servers);
    if (!ok) return;
    await runBusy(async () => {
      showProgress(0, "正在检查全部服务器状态...");
      const statuses = await App().CheckStatus(pendingApplyOpts || { passwords: {} });
      state.statuses = {};
      for (const st of statuses || []) state.statuses[st.serverId] = st;
      renderServers();
      renderDetail();
      renderHeader();
      hideProgress();
      const online = (statuses || []).filter((s) => s.online).length;
      setStatus("状态检查完成 · " + (statuses || []).length + " 台服务器 · 在线 " + online + " 台");
    });
  });

  el.btnPing.addEventListener("click", async () => {
    const s = selectedServer();
    if (!s) return;
    const target = el.pingInput.value.trim() || (s.probeIp || "");
    if (!target) {
      showModal("请输入要 ping 的目标地址。", "提示");
      return;
    }
    await runBusy(async () => {
      showProgress(0, "正在从 " + s.name + " ping " + target + "...");
      const pw = s.sshPassword || (pendingApplyOpts.passwords || {})[s.id] || "";
      const res = await App().Ping(s.id, target, pw);
      hideProgress();
      el.detailLog.hidden = false;
      el.detailLog.textContent = "$ ping " + target + "\n" + (res.output || "") +
        (res.ok ? "\n→ 通，" + res.rttMs + " ms" : "\n→ 不通");
      setStatus(res.ok ? ("Ping 通 · " + res.rttMs + " ms") : "Ping 不通");
    });
  });

  el.btnPreviewCfg.addEventListener("click", async () => {
    const s = selectedServer();
    if (!s) return;
    try {
      const cfg = await App().PreviewConfig(s.id);
      showTextModal(s.name + " · wg0.conf", cfg);
    } catch (e) {
      showModal((e && e.message) || String(e), "预览失败", true);
    }
  });

  // 本机接入
  el.btnLocalConnect.addEventListener("click", async () => {
    await runBusy(async () => {
      showProgress(0, "正在接入本机（如弹出 UAC 请选择「是」）...");
      try {
        const st = await App().ConnectLocal();
        state.localStatus = st;
        hideProgress();
        await refreshState();
        renderLocal();
        setStatus(st.connected ? "本机已接入组网" + (st.tunnelIp ? " · " + st.tunnelIp : "") : "隧道服务已启动");
      } catch (e) {
        hideProgress();
        await refreshLocalStatus();
        throw e;
      }
    });
  });

  el.btnLocalDisconnect.addEventListener("click", async () => {
    await runBusy(async () => {
      showProgress(0, "正在断开本机隧道...");
      try {
        const st = await App().DisconnectLocal();
        state.localStatus = st;
        hideProgress();
        renderLocal();
        setStatus("本机已断开组网");
      } catch (e) {
        hideProgress();
        await refreshLocalStatus();
        throw e;
      }
    });
  });

  // 客户端
  el.btnAddClient.addEventListener("click", () => {
    editingClientId = null;
    el.clientTitle.textContent = "添加客户端";
    el.cfName.value = "";
    el.cfTunnel.value = "";
    el.clientMask.hidden = false;
    setTimeout(() => el.cfName.focus(), 0);
  });
  el.clientCancel.addEventListener("click", () => (el.clientMask.hidden = true));
  el.clientSave.addEventListener("click", async () => {
    const draft = { id: editingClientId || "", name: el.cfName.value.trim(), tunnelIp: el.cfTunnel.value.trim(), privateKey: "", publicKey: "", presharedKey: "", keepalive: 25, local: false };
    try {
      const prev = (state.network.clients || []).find((c) => (c.id || c.id) === editingClientId);
      if (prev) {
        draft.privateKey = prev.privateKey || "";
        draft.presharedKey = prev.presharedKey || "";
        draft.local = !!prev.local;
      }
      const st = await App().SaveClient(draft);
      el.clientMask.hidden = true;
      applyState(st);
      setStatus("已保存客户端 " + draft.name);
    } catch (e) {
      showModal((e && e.message) || String(e), "保存失败", true);
    }
  });

  el.clientList.addEventListener("click", async (e) => {
    const item = e.target.closest(".client-item");
    if (!item) return;
    const btn = e.target.closest("button");
    if (!btn) return;
    const id = item.dataset.id;
    const act = btn.dataset.act;
    if (act === "export") {
      try {
        const cfg = await App().ExportClientConfig(id);
        showTextModal("客户端 WireGuard 配置", cfg);
      } catch (err) {
        showModal((err && err.message) || String(err), "导出失败", true);
      }
    } else if (act === "delete") {
      if (!confirm("确定删除该客户端？")) return;
      await runBusy(async () => {
        const st = await App().DeleteClient(id);
        applyState(st);
        setStatus("已删除客户端");
      });
    }
  });

  // 更新
  el.btnCheckUpdate.addEventListener("click", async () => {
    el.updateMask.hidden = false;
    renderUpdateModal();
    try {
      const st = await App().CheckUpdate();
      applyUpdateState(st);
      if (st && !st.has_update && !st.error) setStatus("当前已是最新版本 v" + st.current_version);
    } catch (e) {
      const msg = (e && e.message) || String(e);
      setStatus("检查更新失败: " + msg);
      applyUpdateState({ ...(state.update || {}), checking: false, error: msg, checked_at: Math.floor(Date.now() / 1000) });
    }
    renderUpdateModal();
  });
  el.updateClose.addEventListener("click", () => {
    if (state.update && state.update.downloading) return;
    el.updateMask.hidden = true;
  });
  el.updateRelease.addEventListener("click", () => {
    const u = state.update;
    if (u && u.release_url) openExternal(u.release_url);
  });
  el.updateAction.addEventListener("click", async () => {
    const u = state.update;
    if (!u || !u.has_update) return;
    try {
      if (u.downloaded) {
        el.updateAction.disabled = true;
        el.updateAction.textContent = "正在重启安装…";
        await App().InstallUpdate();
        setStatus("正在安装更新并重启…");
        return;
      }
      await App().DownloadUpdate();
      setStatus("更新已下载，点击「重启并安装」完成更新");
    } catch (e) {
      const msg = (e && e.message) || String(e);
      setStatus("更新失败: " + msg);
      showModal(msg, "更新失败", true);
      await refreshUpdateState();
    }
  });

  // 凭据弹窗按钮
  el.credCancel.addEventListener("click", () => {
    el.credMask.hidden = true;
    if (credResolver) {
      const r = credResolver;
      credResolver = null;
      r(null);
    }
  });
  el.credOk.addEventListener("click", () => {
    el.credMask.hidden = true;
    if (credResolver) {
      const r = credResolver;
      credResolver = null;
      r(collectCreds());
    }
  });

  // 通用弹窗
  el.modalOk.addEventListener("click", hideModal);
  el.modalMask.addEventListener("click", (e) => {
    if (e.target === el.modalMask) hideModal();
  });
  el.modalCopy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(el.modalTextarea.value);
      setStatus("已复制到剪贴板");
    } catch (e) {
      el.modalTextarea.select();
      document.execCommand("copy");
      setStatus("已复制到剪贴板");
    }
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      if (!el.updateMask.hidden && !(state.update && state.update.downloading)) el.updateMask.hidden = true;
      else if (!el.modalMask.hidden) hideModal();
      else if (!el.editMask.hidden) el.editMask.hidden = true;
      else if (!el.clientMask.hidden) el.clientMask.hidden = true;
      else if (!el.applyMask.hidden && el.applyClose.disabled === false) el.applyMask.hidden = true;
    }
  });

  // ---------- 后端事件 ----------
  onEvent("status", (msg) => setStatus(String(msg)));
  onEvent("progress", (payload) => {
    if (payload && typeof payload === "object") showProgress(payload.percent, payload.message);
  });
  onEvent("apply", (ev) => applyStepEvent(ev));
  onEvent("server-status", (st) => {
    if (!st || !st.serverId) return;
    state.statuses[st.serverId] = st;
    renderServers();
    renderDetail();
    renderHeader();
  });
  onEvent("update-state", (st) => {
    const prev = state.update;
    applyUpdateState(st);
    if (st && st.has_update && !st.checking && !st.error && (!prev || !prev.has_update)) {
      setStatus("发现新版本 v" + st.latest_version + "，点击右下角「检查更新」下载安装");
    }
  });

  // ---------- 初始化 ----------
  (async function init() {
    try {
      await refreshState();
      await refreshUpdateState();
      refreshLocalStatus();
      setStatus("就绪 · 添加 Hub 与 Spoke 服务器后点击「应用配置到全部」");
    } catch (e) {
      console.error("init failed", e);
      setStatus("初始化失败: " + ((e && e.message) || e));
    }
  })();
})();
