"use strict";

const byId = id => document.getElementById(id);
const labels = {
  vi: {
    tab: "Đăng nhập · Clusterium", title: "Đăng nhập Viewer",
    intro: "Xem thông tin và log Pod ngay trên bản đồ.",
    username: "Tên đăng nhập", password: "Mật khẩu", back: "Về bản đồ",
    submit: "Đăng nhập", enrollTitle: "Tạo mật khẩu Viewer",
    enrollIntro: "Lời mời dùng một lần. Chọn mật khẩu riêng, dài ít nhất 15 byte UTF-8.",
    enrollSubmit: "Lưu mật khẩu", short: "Mật khẩu phải có ít nhất 15 byte.",
    invalidInvite: "Mã không hợp lệ, đã hết hạn hoặc không lưu được.",
    retry: "Quá nhiều lần thử. Vui lòng đợi rồi thử lại.",
    invalidLogin: "Không đăng nhập được. Kiểm tra tên đăng nhập và mật khẩu.",
    saved: "Đã lưu mật khẩu. Nhập lại để đăng nhập.",
    offline: "Không kết nối được. Vui lòng thử lại.",
    options: "Cách đăng nhập", member: "Tài khoản", setup: "Dùng mã kích hoạt",
    memberTitle: "Đăng nhập Clusterium", memberIntro: "Dùng tài khoản riêng để mở bản đồ và các mục bạn được cấp quyền.",
    setupTitle: "Đặt mật khẩu", setupIntro: "Nhập mã dùng một lần do quản trị viên cấp và đặt mật khẩu mới, dài ít nhất 15 byte UTF-8.",
    code: "Mã dùng một lần", newPassword: "Mật khẩu mới",
  },
  en: {
    tab: "Sign in · Clusterium", title: "Viewer sign-in",
    intro: "Open Pod details and logs directly on the map.",
    username: "Username", password: "Password", back: "Back to map",
    submit: "Sign in", enrollTitle: "Create a Viewer password",
    enrollIntro: "This invitation works once. Choose a unique password of at least 15 UTF-8 bytes.",
    enrollSubmit: "Save password", short: "Use at least 15 bytes for the password.",
    invalidInvite: "The code is invalid, has expired, or could not be saved.",
    retry: "Too many attempts. Wait and try again.",
    invalidLogin: "Could not sign in. Check your username and password.",
    saved: "Password saved. Enter it again to sign in.",
    offline: "Could not connect. Try again.",
    options: "Sign-in method", member: "Personal account", setup: "Use an enrollment code",
    memberTitle: "Sign in to Clusterium", memberIntro: "Use your personal account to open the map and the tools you have access to.",
    setupTitle: "Set a password", setupIntro: "Enter the one-time code from your administrator and choose a new password of at least 15 UTF-8 bytes.",
    code: "One-time code", newPassword: "New password",
  },
};

function savedLanguage() {
  try {
    if (JSON.parse(localStorage.getItem("clusterium.display.v1") || "{}")?.language === "en") return "en";
  } catch {
    // The form still works if storage is unavailable.
  }
  return "vi";
}

const language = savedLanguage();
const copy = labels[language];
document.documentElement.lang = language;
document.title = copy.tab;
byId("username-title").textContent = copy.username;
byId("back-title").textContent = copy.back;
byId("enrollment-title").textContent = copy.code;
byId("sign-in-options").setAttribute("aria-label", copy.options);
byId("sign-in-member").textContent = copy.member;
byId("sign-in-setup").textContent = copy.setup;

let invite = /^[a-f0-9]{64}$/.test(location.hash.slice(1)) ? location.hash.slice(1) : "";
const options = new URLSearchParams(location.search || "");
const accountSetup = options.get("setup") === "account";
const accountLogin = options.get("method") === "account";
if (location.hash || location.pathname !== "/sign-in") history.replaceState(null, "", "/sign-in");
let mode = invite ? "legacy" : accountSetup ? "setup" : accountLogin ? "member" : "viewer";
let interacted = mode !== "viewer", signInAttempt;

function clearCredentials() {
  byId("password").value = "";
  byId("enrollment-code").value = "";
}

function renderMode() {
  const oneTime = mode === "legacy" || mode === "setup";
  byId("sign-in-options").hidden = mode === "legacy";
  for (const candidate of ["viewer", "member", "setup"]) byId("sign-in-" + candidate).setAttribute("aria-pressed", String(candidate === mode));
  byId("title").textContent = mode === "legacy" ? copy.enrollTitle : mode === "setup" ? copy.setupTitle : mode === "member" ? copy.memberTitle : copy.title;
  byId("intro").textContent = mode === "legacy" ? copy.enrollIntro : mode === "setup" ? copy.setupIntro : mode === "member" ? copy.memberIntro : copy.intro;
  byId("password-title").textContent = oneTime ? copy.newPassword : copy.password;
  byId("password").autocomplete = oneTime ? "new-password" : "current-password";
  byId("enrollment-title").hidden = mode !== "setup";
  byId("enrollment-code").hidden = mode !== "setup";
  byId("enrollment-code").required = mode === "setup";
  byId("go").textContent = oneTime ? copy.enrollSubmit : copy.submit;
}

for (const candidate of ["viewer", "member", "setup"]) {
  byId("sign-in-" + candidate).onclick = () => {
    if (signInAttempt || mode === candidate) return;
    interacted = true;
    const memberName = mode === "viewer" ? "" : byId("username").value;
    mode = candidate;
    byId("username").value = mode === "viewer" ? "viewer" : memberName;
    clearCredentials();
    byId("notice").textContent = "";
    renderMode();
    byId("username").focus();
  };
}

if (mode === "setup" || mode === "member") byId("username").value = "";
renderMode();

// Cookies stay scoped to /ops/. Do not interrupt enrollment or a sign-in in progress.
async function resumeSession() {
  try {
    const response = await fetch("/ops/private-console/v1/session", {
      headers: {"X-Clusterium-Console": "1"}, credentials: "same-origin",
      cache: "no-store", redirect: "error", signal: AbortSignal.timeout(5000),
    });
    if (response.ok && !interacted) location.replace("/?mode=private");
  } catch {
    // Keep the sign-in form available if the session check is offline.
  }
}
byId("sign-in").oninput = () => { interacted = true; };
if (!interacted) resumeSession();

byId("sign-in").onsubmit = async event => {
  event.preventDefault();
  if (signInAttempt) return;
  interacted = true;
  const username = byId("username").value;
  const password = byId("password").value;
  const code = byId("enrollment-code").value;
  const enrollment = mode === "legacy" || mode === "setup";
  if (enrollment && new TextEncoder().encode(password).length < 15) {
    byId("notice").textContent = copy.short;
    return;
  }

  clearCredentials();
  const task = new AbortController();
  signInAttempt = task;
  byId("go").disabled = true;
  const headers = {"Content-Type":"application/json","X-Clusterium-Console":"1"};
  const params = {username, password};
  let path = "/ops/auth/view", method = "POST";
  if (mode === "legacy") {
    path = "/ops/auth/enroll";
    headers["X-Clusterium-Invite"] = invite;
  } else if (mode === "member") {
    path = "/ops/auth/account";
  } else if (mode === "setup") {
    path = "/ops/auth/account";
    method = "PUT";
    params.code = code;
  }

  try {
    const response = await fetch(path, {
      method, headers, body: JSON.stringify(params), credentials: "same-origin",
      cache: "no-store", redirect: "error", signal: AbortSignal.any([task.signal, AbortSignal.timeout(15000)]),
    });
    if (task.signal.aborted) return;
    if (!response.ok) {
      byId("notice").textContent = response.status === 429 ? copy.retry : enrollment ? copy.invalidInvite : copy.invalidLogin;
      return;
    }
    if (enrollment) {
      mode = mode === "legacy" ? "viewer" : "member";
      invite = "";
      renderMode();
      byId("notice").textContent = copy.saved;
      byId("password").focus();
      return;
    }
    location.assign("/?mode=private");
  } catch {
    if (!task.signal.aborted) byId("notice").textContent = copy.offline;
  } finally {
    signInAttempt = undefined;
    byId("go").disabled = false;
  }
};

window.addEventListener("pagehide", () => {
  signInAttempt?.abort();
  invite = "";
  clearCredentials();
});
