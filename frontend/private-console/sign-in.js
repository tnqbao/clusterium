"use strict";
const byId=(id)=>document.getElementById(id);
const labels = {
  vi: {
    tab: "Đăng nhập · Clusterium", title: "Đăng nhập Clusterium",
    intro: "Dùng tên đăng nhập và mật khẩu để vào bản đồ.",
    setup: "Dùng mã kích hoạt", setupTitle: "Đặt mật khẩu", code: "Mã dùng một lần", newPassword: "Mật khẩu mới",
    setupIntro: "Nhập mã từ quản trị viên và chọn mật khẩu mới dài ít nhất 15 byte UTF-8.",
    username: "Tên đăng nhập", password: "Mật khẩu", back: "Vào với tư cách khách",
    keyTitle: "Đăng nhập bằng khóa", keyIntro: "Nhập khóa truy cập Clusterium.", keyLabel: "Khóa truy cập",
    useKey: "Đăng nhập bằng khóa", usePassword: "Đăng nhập bằng mật khẩu",
    badKey: "Khóa không hợp lệ hoặc đã hết hạn.",
    submit: "Đăng nhập", enrollTitle: "Tạo mật khẩu Viewer",
    enrollIntro: "Lời mời dùng một lần. Chọn mật khẩu riêng, dài ít nhất 15 byte UTF-8.",
    enrollSubmit: "Lưu mật khẩu", short: "Mật khẩu phải có ít nhất 15 byte.",
    invalidInvite: "Lời mời không hợp lệ, đã hết hạn hoặc không lưu được.",
    retry: "Quá nhiều lần thử. Vui lòng đợi rồi thử lại.",
    invalidLogin: "Không đăng nhập được. Kiểm tra tên đăng nhập và mật khẩu.",
    saved: "Đã lưu mật khẩu. Nhập lại để đăng nhập.",
    offline: "Không kết nối được. Vui lòng thử lại.",
  },
  en: {
    tab: "Sign in · Clusterium", title: "Sign in to Clusterium",
    intro: "Use your username and password to open the map.",
    setup: "Use an enrollment code", setupTitle: "Set a password", code: "One-time code", newPassword: "New password",
    setupIntro: "Enter the code from your administrator and choose a new password of at least 15 UTF-8 bytes.",
    username: "Username", password: "Password", back: "Visit as guest",
    keyTitle: "Sign in with a key", keyIntro: "Enter your Clusterium access key.", keyLabel: "Access key",
    useKey: "Sign in with a key", usePassword: "Sign in with a password",
    badKey: "The key is invalid or has expired.",
    submit: "Sign in", enrollTitle: "Create a Viewer password",
    enrollIntro: "This invitation works once. Choose a unique password of at least 15 UTF-8 bytes.",
    enrollSubmit: "Save password", short: "Use at least 15 bytes for the password.",
    invalidInvite: "The invitation is invalid, has expired, or could not be saved.",
    retry: "Too many attempts. Wait and try again.",
    invalidLogin: "Could not sign in. Check your username and password.",
    saved: "Password saved. Enter it again to sign in.",
    offline: "Could not connect. Try again.",
  },
};
function savedDisplay() {
  try {
    return JSON.parse(localStorage.getItem("clusterium.display.v1") || "{}") || {};
  } catch {
    return {};
  }
}
const display = savedDisplay();
const language = display.language === "en" ? "en" : "vi";
if (["console", "landing", "contrast", "dusk", "sand"].includes(display.theme)) document.documentElement.dataset.consoleTheme = display.theme;
const copy = labels[language];
document.documentElement.lang = language;
document.title = copy.tab;
byId("username-title").textContent = copy.username;
byId("password-title").textContent = copy.password;
byId("back-title").textContent = copy.back;


const inviteCandidate = location.hash.slice(1);
let invite = /^[a-f0-9]{64}$/.test(inviteCandidate) ? inviteCandidate : "";
const options = new URLSearchParams(location.search);
const keySignIn = !invite && options.get("method") === "key";
const enrollment = !invite && !keySignIn && options.get("setup") === "account";
const namedSignIn = !invite && !keySignIn && !enrollment && options.get("method") === "account";
if (location.hash || location.pathname !== "/sign-in") {
  history.replaceState(null, "", keySignIn ? "/sign-in?method=key" : enrollment ? "/sign-in?setup=account" : "/sign-in");
}
if (enrollment || namedSignIn) byId("username").value = "";

function view() {
  const setup = Boolean(invite) || enrollment;
  byId("title").textContent = invite ? copy.enrollTitle : enrollment ? copy.setupTitle : keySignIn ? copy.keyTitle : copy.title;
  byId("intro").textContent = invite ? copy.enrollIntro : enrollment ? copy.setupIntro : keySignIn ? copy.keyIntro : copy.intro;
  byId("sign-in").hidden = keySignIn;
  byId("key-sign-in").hidden = !keySignIn;
  byId("key-title").textContent = copy.keyLabel;
  byId("key-go").textContent = copy.submit;
  byId("other-sign-in").hidden = Boolean(invite);
  byId("other-sign-in").href = keySignIn ? "/sign-in" : "/sign-in?method=key";
  byId("other-sign-in").textContent = keySignIn ? copy.usePassword : copy.useKey;
  byId("setup-link").hidden = Boolean(invite) || keySignIn;
  byId("setup-link").href = enrollment ? "/sign-in?method=account" : "/sign-in?setup=account";
  byId("setup-link").textContent = enrollment ? copy.usePassword : copy.setup;
  byId("enrollment-title").textContent = copy.code;
  byId("enrollment-title").hidden = !enrollment;
  byId("enrollment-code").hidden = !enrollment;
  byId("enrollment-code").required = enrollment;
  byId("password-title").textContent = setup ? copy.newPassword : copy.password;
  byId("password").autocomplete = setup ? "new-password" : "current-password";
  byId("go").textContent = setup ? copy.enrollSubmit : copy.submit;
}

view();

// Auth cookies stay scoped to /ops/. An explicit method or editing the form wins over resume.
let interacted = false, passwordRequest;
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

if (!invite && !keySignIn && !enrollment && !namedSignIn) resumeSession();
byId("sign-in").oninput = () => { interacted = true; };

byId("sign-in").onsubmit = async event => {
  event.preventDefault();
  if (keySignIn || passwordRequest) return;
  interacted = true;
  const username = byId("username").value;
  const password = byId("password").value;
  const code = byId("enrollment-code").value.trim();
  byId("password").value = "";
  byId("enrollment-code").value = "";
  if ((invite || enrollment) && new TextEncoder().encode(password).length < 15) {
    byId("notice").textContent = copy.short;
    byId("password").focus();
    return;
  }
  if (enrollment && !/^[a-f0-9]{64}$/.test(code)) {
    byId("notice").textContent = copy.invalidInvite;
    byId("enrollment-code").focus();
    return;
  }
  const task = new AbortController();
  passwordRequest = task;
  byId("go").disabled = true;
  byId("notice").textContent = "";
  const headers = {"Content-Type":"application/json", "X-Clusterium-Console":"1"};
  if (invite) headers["X-Clusterium-Invite"] = invite;
  const method = enrollment ? "PUT" : "POST";
  const path = invite ? "/ops/auth/enroll" : enrollment || username !== "viewer" ? "/ops/auth/account" : "/ops/auth/view";
  try {
    const response = await fetch(path, {
      method, headers, body: JSON.stringify(enrollment ? {username, password, code} : {username, password}),
      credentials: "same-origin", cache: "no-store", redirect: "error",
      signal: AbortSignal.any([AbortSignal.timeout(15000), task.signal]),
    });
    if (task.signal.aborted) return;
    if (response.status !== 204) {
      byId("notice").textContent = response.status === 429 ? copy.retry : invite || enrollment ? copy.invalidInvite : copy.invalidLogin;
      return;
    }
    if (invite) {
      invite = "";
      view();
      byId("notice").textContent = copy.saved;
      byId("password").focus();
      return;
    }
    location.assign("/?mode=private");
  } catch {
    if (!task.signal.aborted) byId("notice").textContent = copy.offline;
  } finally {
    passwordRequest = undefined;
    byId("go").disabled = false;
  }
};

let keyRequest;
byId("key-sign-in").onsubmit = async event => {
  event.preventDefault();
  if (!keySignIn || keyRequest) return;
  const field = byId("access-key");
  const key = field.value.trimEnd();
  field.value = "";
  if (!/^[a-f0-9]{64}$/.test(key)) {
    byId("key-notice").textContent = copy.badKey;
    field.focus();
    return;
  }
  const task = new AbortController();
  keyRequest = task;
  byId("key-go").disabled = true;
  byId("key-notice").textContent = "";
  try {
    const response = await fetch("/ops/auth/key", {
      method: "POST", credentials: "same-origin", cache: "no-store", redirect: "error",
      headers: {"Content-Type": "application/json", "X-Clusterium-Console": "1"},
      signal: AbortSignal.any([AbortSignal.timeout(15000), task.signal]),
      body: JSON.stringify({key}),
    });
    if (task.signal.aborted) return;
    if (response.status === 204) {
      location.assign("/?mode=private");
      return;
    }
    byId("key-notice").textContent = response.status === 429 ? copy.retry : copy.badKey;
    field.focus();
  } catch {
    if (!task.signal.aborted) byId("key-notice").textContent = copy.offline;
  } finally {
    keyRequest = undefined;
    byId("key-go").disabled = false;
  }
};
window.addEventListener("pagehide", () => {
  keyRequest?.abort();
  passwordRequest?.abort();
  invite = "";
  for (const id of ["access-key", "password", "enrollment-code"]) byId(id).value = "";
});
