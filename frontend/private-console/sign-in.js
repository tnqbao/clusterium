"use strict";
const byId=(id)=>document.getElementById(id);
const candidate=location.hash.slice(1);
let invite=/^[a-f0-9]{64}$/.test(candidate)?candidate:"";
if(location.hash || location.pathname !== "/sign-in") history.replaceState(null, "", "/sign-in");
function view(){
  byId("title").textContent=invite?"Tạo mật khẩu Viewer":"Đăng nhập Viewer";
  byId("intro").textContent=invite?"Lời mời dùng một lần. Dùng một mật khẩu riêng, ít nhất 15 ký tự ASCII (hoặc 15 byte UTF-8).":"Đăng nhập Viewer để xem log. Control vẫn có bước xác thực riêng.";
  byId("password").autocomplete=invite?"new-password":"current-password";
  byId("go").textContent=invite?"Lưu mật khẩu":"Đăng nhập";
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
 if(invite&&new TextEncoder().encode(password).length<15){byId("notice").textContent="Mật khẩu phải có ít nhất 15 byte.";return}
 byId("password").value="";
 byId("go").disabled=true;
 const h={"Content-Type":"application/json","X-Clusterium-Console":"1"};
 if(invite)h["X-Clusterium-Invite"]=invite;
 try{
  const res=await fetch(invite?"/ops/auth/enroll":"/ops/auth/view",{method:"POST",headers:h,body:JSON.stringify({username,password}),credentials:"same-origin",cache:"no-store",signal:AbortSignal.timeout(15000)});
  if(!res.ok){
   byId("notice").textContent=invite?"Lời mời không hợp lệ, hết hạn hoặc không lưu được.":res.status===429?"Quá nhiều lần thử. Chờ rồi thử lại.":"Không đăng nhập được. Kiểm tra username và mật khẩu.";
   return;
  }
  if(invite){invite="";view();byId("notice").textContent="Đã đặt mật khẩu. Nhập lại để đăng nhập.";byId("password").focus();return}
  location.assign("/?mode=private");
 }catch{byId("notice").textContent="Không kết nối được, thử lại."}
 finally{byId("go").disabled=false}
};
