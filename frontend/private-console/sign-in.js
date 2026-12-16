"use strict";
const byId=(id)=>document.getElementById(id);
const labels = {
  vi: {
    tab: "Đăng nhập · Clusterium", title: "Đăng nhập Viewer",
    intro: "Xem thông tin và log Pod ngay trên bản đồ.",
    username: "Tên đăng nhập", password: "Mật khẩu", back: "Về bản đồ",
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
    tab: "Sign in · Clusterium", title: "Viewer sign-in",
    intro: "Open Pod details and logs directly on the map.",
    username: "Username", password: "Password", back: "Back to map",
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
byId("password-title").textContent = copy.password;
byId("back-title").textContent = copy.back;

const candidate=location.hash.slice(1);
let invite=/^[a-f0-9]{64}$/.test(candidate)?candidate:"";
if(location.hash || location.pathname !== "/sign-in") history.replaceState(null, "", "/sign-in");
function view(){
  byId("title").textContent = invite ? copy.enrollTitle : copy.title;
  byId("intro").textContent = invite ? copy.enrollIntro : copy.intro;
  byId("password").autocomplete = invite ? "new-password" : "current-password";
  byId("go").textContent = invite ? copy.enrollSubmit : copy.submit;
}
view();

// Cookies stay scoped to /ops/. Do not interrupt enrollment or a sign-in in progress.
let submitted = false;
async function resumeSession() {
  try {
    const response = await fetch("/ops/private-console/v1/session", {
      headers: {"X-Clusterium-Console": "1"}, credentials: "same-origin",
      cache: "no-store", redirect: "error", signal: AbortSignal.timeout(5000),
    });
    if (response.ok && !submitted) location.replace("/?mode=private");
  } catch {
    // Keep the sign-in form available if the session check is offline.
  }
}
if (!invite) resumeSession();

byId("sign-in").onsubmit=async ev=>{
 submitted = true;
 ev.preventDefault();
 const username=byId("username").value;
 const password=byId("password").value;
 if(invite&&new TextEncoder().encode(password).length<15){byId("notice").textContent=copy.short;return}
 byId("password").value="";
 byId("go").disabled=true;
 const h={"Content-Type":"application/json","X-Clusterium-Console":"1"};
 if(invite)h["X-Clusterium-Invite"]=invite;
 try{
  const res=await fetch(invite?"/ops/auth/enroll":"/ops/auth/view",{method:"POST",headers:h,body:JSON.stringify({username,password}),credentials:"same-origin",cache:"no-store",signal:AbortSignal.timeout(15000)});
  if(!res.ok){
   byId("notice").textContent=invite?copy.invalidInvite:res.status===429?copy.retry:copy.invalidLogin;
   return;
  }
  if(invite){invite="";view();byId("notice").textContent=copy.saved;byId("password").focus();return}
  location.assign("/?mode=private");
 }catch{byId("notice").textContent=copy.offline}
 finally{byId("go").disabled=false}
};
