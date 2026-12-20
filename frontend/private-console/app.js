"use strict";

// The shell is public; inventory and logs require an authenticated session.
const el = id => document.getElementById(id);
const urlParams = new URLSearchParams(location.search);
const privateView = urlParams.get("mode") === "private" && !urlParams.has("share");
el("workspace-home").href = privateView ? "/?mode=private" : urlParams.get("share") === "view" ? "/?share=view" : "/?mode=guest";

const copyVI = {
  "Settings navigation": "Điều hướng cài đặt",
  "General": "Chung",
  "Workspace preferences": "Tùy chọn không gian làm việc",
  "Configure how Clusterium looks and how the map displays your cluster.": "Tùy chỉnh giao diện Clusterium và cách bản đồ hiển thị cụm.",
  "Manage user accounts, access keys, and app tokens according to your permissions.": "Quản lý tài khoản, khóa truy cập và token ứng dụng theo quyền của bạn.",
  "Named users": "Tài khoản người dùng",
  "Appearance": "Giao diện",
  "General sections": "Các mục cài đặt chung",
  "Website theme": "Giao diện trang web",
  "Console Dark": "Console tối",
  "Clusterium Light": "Clusterium sáng",
  "High Contrast": "Tương phản cao",
  "Midnight Violet": "Tím đêm",
  "Warm Sand": "Cát ấm",
  "Applies to the map, terminal, inspector, and sign-in in this browser.": "Áp dụng cho bản đồ, terminal, bảng chi tiết và trang đăng nhập trên trình duyệt này.",
  "No access settings for this session": "Phiên này không có quyền cài đặt truy cập",
  "Viewer and scoped-key sessions only have the access already granted to them.": "Phiên Viewer và phiên dùng khóa giới hạn chỉ có các quyền đã được cấp.",
  "Sign in to manage access": "Đăng nhập để quản lý quyền truy cập",
  "Access controls depend on the permissions of your signed-in account.": "Các tùy chọn truy cập phụ thuộc vào quyền của tài khoản đăng nhập.",
  "Users & Access": "Người dùng và quyền truy cập",
  "Give each person their own sign-in and only the namespaces and permissions they need. This does not change the public map.": "Cấp tài khoản riêng và chỉ chọn namespace, quyền cần thiết. Bản đồ công khai không thay đổi.",
  "Create user": "Tạo người dùng",
  "My account": "Tài khoản của tôi",
  "Account menu": "Menu tài khoản",
  "Account": "Tài khoản",
  "Account role": "Vai trò tài khoản",
  "Member": "Thành viên",
  "Owner": "Chủ sở hữu",
  "The owner can manage users and run enabled cluster actions. Only one named owner can be enrolled.": "Chủ sở hữu có thể quản lý người dùng và thực hiện các thao tác cụm đã bật. Chỉ có thể tạo một tài khoản chủ sở hữu.",
  "Change password": "Đổi mật khẩu",
  "Current password": "Mật khẩu hiện tại",
  "New password": "Mật khẩu mới",
  "App tokens": "Token ứng dụng",
  "App tokens inherit the account’s read permissions. They are not Kubernetes credentials.": "Token ứng dụng kế thừa quyền đọc của tài khoản. Đây không phải thông tin xác thực Kubernetes.",
  "Active": "Đang hoạt động",
  "Awaiting password setup": "Chờ đặt mật khẩu",
  "Get new enrollment code": "Lấy mã kích hoạt mới",
  "Issue a new code and invalidate the old one?": "Cấp mã mới và vô hiệu hóa mã cũ?",
  "Manage tokens": "Quản lý token",
  "Could not verify the current password. Check it or sign in again.": "Không xác minh được mật khẩu hiện tại. Hãy kiểm tra hoặc đăng nhập lại.",
  "Token name": "Tên token",
  "Create token": "Tạo token",
  "Copy": "Sao chép",
  "Copied.": "Đã sao chép.",
  "Select and copy the value manually.": "Hãy chọn và sao chép theo cách thủ công.",
  "Single-use account code": "Mã tài khoản dùng một lần",
  "Copy this code now and share it privately with the username. At /sign-in, choose “Use an enrollment code.” The code cannot be shown again.": "Sao chép mã và gửi riêng cùng tên đăng nhập. Tại /sign-in, chọn “Dùng mã kích hoạt”. Không thể xem lại mã.",
  "New app token": "Token ứng dụng mới",
  "Copy this token now. It cannot be shown again.": "Sao chép token ngay. Không thể xem lại token này.",
  "Reset password": "Đặt lại mật khẩu",
  "Reset this password? This ends the user’s sessions.": "Đặt lại mật khẩu này? Các phiên của người dùng sẽ kết thúc.",
  "Confirm reset": "Xác nhận đặt lại",
  "Revoke this user and end their access?": "Thu hồi người dùng này và kết thúc quyền truy cập của họ?",
  "Revoke this token and end its sessions?": "Thu hồi token này và kết thúc các phiên của nó?",
  "Could not load access settings. Reopen Settings to retry.": "Không tải được cài đặt quyền truy cập. Hãy mở lại Cài đặt để thử lại.",
  "Check the name, selected access, or password and try again.": "Kiểm tra tên, quyền đã chọn hoặc mật khẩu rồi thử lại.",
  "Result unknown. Reopen Settings to check before retrying.": "Chưa rõ kết quả. Hãy mở lại Cài đặt để kiểm tra trước khi thử lại.",
  "Password must contain at least 15 UTF-8 bytes.": "Mật khẩu phải có ít nhất 15 byte UTF-8.",
  "No named users.": "Chưa có người dùng riêng.",
  "No app tokens.": "Chưa có token ứng dụng.",
  "Sign out before using another credential.": "Đăng xuất trước khi dùng thông tin xác thực khác.",
  "This account does not grant that command.": "Tài khoản này không có quyền chạy lệnh đó.",
  "Access keys": "Khóa truy cập",
  "Select a Pod on the map to see its details.": "Chọn một Pod trên bản đồ để xem chi tiết.",
  "Grant read access to selected namespaces. The public map is unchanged.": "Cấp quyền đọc cho các namespace đã chọn. Bản đồ công khai không thay đổi.",
  "Rotating the admin key invalidates all issued keys.": "Đổi khóa admin sẽ vô hiệu hóa mọi khóa đã cấp.",
  "Key name": "Tên khóa",
  "Expires in (hours)": "Hết hạn sau (giờ)",
  "Use 1–48 characters. Start with a letter or digit; dots, dashes and underscores are allowed.": "Dùng 1–48 ký tự. Bắt đầu bằng chữ cái hoặc chữ số; có thể dùng dấu chấm, gạch ngang và gạch dưới.",
  "Choose a namespace.": "Chọn một namespace.",
  "Namespaces": "Namespace",
  "Read permissions": "Quyền đọc",
  "Pods (required)": "Pod (bắt buộc)",
  "Pod logs": "Log Pod",
  "Events": "Sự kiện",
  "Create key": "Tạo khóa",
  "Save this key now. It cannot be shown again.": "Lưu khóa ngay. Bạn sẽ không xem lại được.",
  "Copy key": "Sao chép khóa",
  "Key copied.": "Đã sao chép khóa.",
  "Select and copy the key manually.": "Hãy chọn và sao chép khóa theo cách thủ công.",
  "Done": "Xong",
  "Active keys": "Khóa đang hoạt động",
  "No active keys.": "Chưa có khóa đang hoạt động.",
  "Expires": "Hết hạn",
  "Revoke": "Thu hồi",
  "Revoke this key and end its sessions?": "Thu hồi khóa này và kết thúc các phiên của khóa?",
  "Confirm revocation": "Xác nhận thu hồi",
  "Cannot load keys. Reopen Settings to retry.": "Không tải được khóa. Mở lại Cài đặt để thử lại.",
  "Check the key name and permissions.": "Kiểm tra tên khóa và quyền.",
  "Result unknown. Reopen Settings and check the active keys before retrying.": "Chưa rõ kết quả. Mở lại Cài đặt và kiểm tra danh sách khóa trước khi thử lại.",
  "Sign out with clusterium logout before using another key.": "Dùng clusterium logout trước khi đăng nhập bằng khóa khác.",
  "This key does not grant that command.": "Khóa này không có quyền chạy lệnh đó.",
  "Map display": "Hiển thị bản đồ",
  "Asset detail": "Chi tiết mô hình",
  "Simple": "Gọn",
  "Detailed": "Chi tiết",
  "Edit mapping JSON": "Chỉnh mapping JSON",
  "Starts with the registered mappings and objects in the current map view. Changes are local to this browser.": "Mở sẵn mapping mặc định và các object trong góc nhìn hiện tại. Thay đổi chỉ áp dụng cho trình duyệt này.",
  "Edit asset, add hidden: true, or use hiddenKinds and hiddenTypes. AutoAsset is the original model.": "Đổi asset, đặt hidden: true hoặc dùng hiddenKinds và hiddenTypes. autoAsset là mẫu tự động ban đầu.",
  "Mapping JSON": "JSON mapping",
  "Open JSON file": "Mở file JSON",
  "Download JSON": "Tải JSON",
  "Reset draft": "Đặt lại bản nháp",
  "Apply": "Áp dụng",
  "Loading current mapping…": "Đang tải mapping hiện tại…",
  "Map settings are unavailable. Close and reopen Settings to retry.": "Chưa lấy được cài đặt bản đồ. Đóng rồi mở lại Settings để thử lại.",
  "Display settings applied.": "Đã áp dụng cài đặt hiển thị.",
  "Applied for this tab; browser storage is unavailable.": "Đã áp dụng cho tab này; không lưu được vào trình duyệt.",
  "Configuration is too large": "File cấu hình quá lớn",
  "Could not read the JSON file.": "Không đọc được file JSON.",
  "Read-only": "Chỉ đọc",
  "Admin": "Admin",
  "Terminal with admin access": "Terminal có quyền quản trị",
  "Review cluster change": "Kiểm tra thay đổi trên cluster",
  "The Kubernetes controller applies this change asynchronously.": "Kubernetes controller thực hiện thay đổi sau khi chấp nhận yêu cầu.",
  "Confirm change": "Xác nhận thay đổi",
  "Read-only terminal": "Terminal chỉ đọc",
  "Viewer menu": "Menu Viewer",
  "Terminal commands": "Lệnh terminal",
  "Kubernetes commands": "Lệnh Kubernetes",
  "Clusterium commands": "Lệnh Clusterium",
  "On the trusted Console node, create the first admin key:": "Tạo khóa admin lần đầu trên node Console tin cậy:",
  "Use the private file path printed on that node. Paste the key only into the masked login prompt, not into the command.": "Dùng đường dẫn tệp riêng được in trên node đó. Chỉ dán khóa vào ô đăng nhập ẩn, không gõ kèm lệnh.",
  "Keyboard shortcuts": "Phím tắt",
  "Scoped admin commands": "Lệnh admin theo phạm vi",
  "Namespace and Kubernetes permissions still apply.": "Vẫn áp dụng phạm vi namespace và quyền Kubernetes.",
  "Optional: the server must allow the target and you must confirm.": "Tùy chọn: máy chủ phải cho phép tài nguyên đích và bạn phải xác nhận.",
  "StatefulSet restart requires an exact per-object grant.": "Khởi động lại StatefulSet cần quyền cấp riêng cho đúng tài nguyên.",
  "update-key shows how to rotate the key on the trusted console host.": "update-key hướng dẫn xoay khóa trên máy chủ console tin cậy.",
  "Tab: Complete · ↑/↓: History · Ctrl+C: Cancel · Ctrl+L: Clear screen": "Tab: Điền lệnh · ↑/↓: Lịch sử · Ctrl+C: Hủy · Ctrl+L: Xóa màn hình",
  "Ctrl+A/E: Start/end of line · Ctrl+U: Delete before cursor": "Ctrl+A/E: Đầu/cuối dòng · Ctrl+U: Xóa trước con trỏ",
  "Expand": "Mở rộng",
  "Restore": "Thu gọn",
  "Help": "Trợ giúp",
  "Tab completes kubectl. Enter runs. Up and Down browse history. Control+C cancels. Control+L clears. Type help for more.": "Tab điền lệnh kubectl. Enter chạy. ↑ và ↓ xem lịch sử. Ctrl+C hủy. Ctrl+L xóa màn hình. Gõ help để xem thêm.",
  "Tab to complete: ": "Nhấn Tab để điền: ",
  "Command output": "Kết quả lệnh",
  "Replace POD with a Pod name, or select one on the map.": "Thay POD bằng tên Pod, hoặc chọn một Pod trên bản đồ.",
  "Unsupported command. Type help for available commands.": "Lệnh không được hỗ trợ. Gõ help để xem các lệnh có sẵn.",
  "Could not run this command. Try again.": "Không chạy được lệnh. Thử lại nhé.",
  "Sharing and access": "Chia sẻ và truy cập",
  "Access mode": "Chế độ truy cập",
  "Guest · public map": "Guest · Bản đồ công khai",
  "Viewer · Pod logs": "Viewer · Log Pod",
  "Editor · not configured": "Editor · Chưa cấu hình",
  "Editor needs a separate write policy. Sharing never grants access.": "Editor cần quyền ghi riêng. Link chia sẻ không cấp quyền.",
  "Open mode": "Mở chế độ",
  "Sign in with an approved Viewer account to read Pod logs. This link does not grant permission.": "Đăng nhập bằng tài khoản Viewer được cấp quyền để đọc log Pod. Link này không cấp quyền.",
  "Share": "Chia sẻ",
  "Share read-only map": "Chia sẻ bản đồ chỉ xem",
  "Anyone with this link can view the public map. No logs or control.": "Ai có link đều xem được bản đồ công khai, không có log hay Control.",
  "Link": "Đường dẫn",
  "Close": "Đóng",
  "Copy link": "Sao chép link",
  "Link copied.": "Đã sao chép link.",
  "Select and copy the link above.": "Chọn và sao chép link ở trên.",
  "Pod logs are not available in the shared view.": "Bản chia sẻ không có log Pod.",
  "Waiting for the public inventory. Try again shortly.": "Đang chờ danh sách công khai. Hãy thử lại sau.",
  "Public inventory": "Danh sách công khai",
  "Settings": "Cài đặt",
  "Back to map": "Về bản đồ",
  "Export settings": "Xuất cài đặt",
  "Download configuration for review. Credentials and unsaved edits are not included.": "Tải cấu hình để kiểm tra, không gồm thông tin xác thực hay thay đổi chưa lưu.",
  "Download settings JSON": "Tải JSON cài đặt",
  "Preparing settings export…": "Đang chuẩn bị tệp cài đặt…",
  "Settings export prepared.": "Tệp cài đặt đã sẵn sàng tải xuống.",
  "Owner sign-in required to export settings.": "Cần đăng nhập bằng quyền chủ sở hữu để xuất cài đặt.",
  "Could not export settings. Try again.": "Không thể xuất cài đặt. Hãy thử lại.",
  "Language": "Ngôn ngữ",
  "Monitoring": "Giám sát",
  "Show traffic on this map": "Hiển thị lưu lượng trên bản đồ này",
  "Cluster-wide eBPF capture": "Thu thập eBPF toàn cluster",
  "Refresh status": "Làm mới trạng thái",
  "Pausing stops traffic collection on configured nodes for everyone. Resource discovery continues. Changes can take a few minutes.": "Tạm dừng sẽ ngừng thu thập lưu lượng trên các node đã cấu hình cho mọi người. Tài nguyên vẫn được cập nhật. Có thể mất vài phút để áp dụng.",
  "Requested: on": "Đã yêu cầu: bật",
  "Requested: paused": "Đã yêu cầu: tạm dừng",
  "Pause capture": "Tạm dừng thu thập",
  "Resume capture": "Tiếp tục thu thập",
  "Pause traffic capture across the cluster?": "Tạm dừng thu thập lưu lượng trên toàn cluster?",
  "Resume traffic capture across the cluster?": "Tiếp tục thu thập lưu lượng trên toàn cluster?",
  "Saving…": "Đang lưu…",
  "Another change was saved first. Refresh and review it before retrying.": "Đã có thay đổi khác. Làm mới và kiểm tra trước khi thử lại.",
  "Capture control is unavailable or not configured.": "Chưa cấu hình hoặc không thể điều khiển thu thập lưu lượng.",
  "Change not confirmed. Refresh before retrying.": "Chưa xác nhận được thay đổi. Làm mới trước khi thử lại.",
  "Cluster-wide status unverified.": "Chưa xác minh được trạng thái toàn cluster.",
  "Reports expired. Refresh to check again.": "Báo cáo đã cũ. Làm mới để kiểm tra lại.",
  "Request saved. Awaiting fresh reports. Refresh to check.": "Đã lưu yêu cầu. Đang chờ báo cáo mới. Hãy làm mới để kiểm tra.",
  "Reporting nodes (last 60s)": "Node gửi báo cáo (60 giây qua)",
  "capturing": "đang thu thập",
  "paused": "tạm dừng",
  "other": "khác",
  "On": "Bật",
  "Off": "Tắt",
  "When off, the map still updates resources but hides traffic lines and vehicles.": "Khi tắt, bản đồ vẫn cập nhật tài nguyên nhưng ẩn đường và xe.",
  "Changes this browser only. It does not turn off node agents.": "Chỉ đổi cách hiển thị trên trình duyệt này, không tắt agent trên node.",
  "Cluster connection": "Kết nối cluster",
  "Server-managed": "Quản lý trên máy chủ",
  "Change credentials in the deployment, not in this public dashboard.": "Đổi thông tin xác thực trong cấu hình triển khai, không nhập vào dashboard công khai.",
  "All namespaces": "Tất cả namespace",
  "View mode": "Chế độ xem",
  "Refresh Pods": "Làm mới Pod",
  "Unlock control": "Mở khóa Control",
  "Sign out": "Đăng xuất",
  "Sign in as Viewer": "Đăng nhập Viewer",
  "The map is public. Sign in to use the terminal and view Pod logs.": "Bản đồ xem tự do. Đăng nhập để dùng terminal và đọc log Pod.",
  "Username": "Tên đăng nhập",
  "Password": "Mật khẩu",
  "Cancel": "Hủy",
  "Sign in": "Đăng nhập",
  "Unlock control mode": "Xác thực chế độ Control",
  "Sign in to confirm Control mode. Cluster writes are disabled.": "Đăng nhập để xác thực chế độ Control. Quyền sửa cluster vẫn tắt.",
  "Verify": "Xác thực",
  "Pod inspector": "Chi tiết Pod",
  "No Pod selected": "Chưa chọn Pod",
  "Pick one on the map to see its details and logs here.": "Chọn Pod trên bản đồ để xem chi tiết và log.",
  "Overview": "Tổng quan",
  "Logs": "Log",
  "Containers": "Container",
  "Previous instance": "Phiên trước",
  "Load logs": "Tải log",
  "Clear": "Xóa",
  "Read-only": "Chỉ đọc",
  "read-only": "chỉ đọc",
  "Close terminal": "Đóng terminal",
  "Show logs": "Mở log",
  "Hide logs": "Ẩn log",
  "Terminal command": "Lệnh terminal",
  "Clusterium terminal • type help for available commands.": "Terminal Clusterium • gõ help để xem lệnh.",
  "Lock": "Khóa",
  "Invalid username or password.": "Tên đăng nhập hoặc mật khẩu không đúng.",
  "Loading…": "Đang tải…",
  "On demand · up to 100 lines / 64 KiB. No streaming or auto-refresh.": "Đọc theo yêu cầu · tối đa 100 dòng / 64 KiB. Không phát liên tục hay tự làm mới.",
  "Previous": "Phiên trước",
  "Current": "Hiện tại",
  "No log lines returned.": "Không có dòng log nào.",
  "No container details available.": "Không có thông tin container.",
  "Select a Pod on the map to see its logs and details.": "Chọn Pod trên bản đồ để xem log và chi tiết.",
  "Updated ": "Cập nhật ",
  "Public view": "Bản đồ công khai",
  "Sign in to view Pod logs.": "Đăng nhập để xem log Pod.",
  "Access not verified": "Chưa xác thực quyền",
  "Status": "Trạng thái",
  "Ready": "Sẵn sàng",
  "Restarts": "Lần khởi động lại",
  "Created": "Ngày tạo",
  "Yes": "Có",
  "No": "Không",
  "Unknown": "Không rõ",
  "Control verified until ": "Control đã xác thực tới ",
  " · writes disabled": " · không có quyền sửa",
  "Request timed out.": "Yêu cầu hết thời gian chờ.",
  "Request failed. Check your connection and retry.": "Yêu cầu thất bại. Kiểm tra kết nối rồi thử lại.",
  "No Pods in this namespace.": "Không có Pod trong namespace này.",
  "Too many attempts. Try again later.": "Thử quá nhiều lần. Hãy thử lại sau.",
  "Sign-in failed. Check your username and password.": "Không đăng nhập được. Kiểm tra tên đăng nhập và mật khẩu.",
  "Sign-out failed. Try again.": "Không đăng xuất được. Hãy thử lại.",
  "Sign-in required for cluster commands.": "Cần đăng nhập để chạy lệnh truy vấn cluster.",
  "No matching Pods.": "Không có Pod phù hợp.",
  "Pod name is ambiguous. Add -n NAMESPACE.": "Trùng tên Pod. Thêm -n NAMESPACE.",
  "Log output is shown in the Pod inspector.": "Log hiển thị trong bảng Chi tiết Pod."
};
const websiteThemes = ["console", "landing", "contrast", "dusk", "sand"];
const prefs = (() => {
  try {
    const value = JSON.parse(localStorage.getItem("clusterium.display.v1") || "{}");
    return {
      language: value.language === "vi" ? "vi" : "en",
      traffic: value.resourcesOnly !== true && value.traffic !== false,
      theme: websiteThemes.includes(value.theme) ? value.theme : "console",
    };
  } catch { return {language: "en", traffic: true, theme: "console"}; }
})();
const tr = text => prefs.language === "vi" && Object.hasOwn(copyVI, text) ? copyVI[text] : text;
const diagnosticsCopy = JSON.parse(el("diagnostics-copy").textContent);
const diagnostic = key => diagnosticsCopy[key][prefs.language];

const staticCopy = [...document.querySelectorAll("button, strong, span, h2, h3, p, [data-copy]")].flatMap(node => {
  if (node.matches("#mode,#control,[data-diagnostic]") || node.children.length > 0 || node.closest("#output")) return [];
  const key = node.dataset.copy || node.textContent.trim();
  return Object.hasOwn(copyVI, key) ? [[node, key]] : [];
});
function syncMapPreferences() {
  el("map").contentWindow?.postMessage({type:"clusterium:display", language:prefs.language,
    showTraffic:prefs.traffic, theme:prefs.theme, mapSettings:true}, location.origin);
}
function updatePreferences() {
  document.documentElement.lang = prefs.language;
  document.documentElement.dataset.consoleTheme = prefs.theme;
  for (const theme of websiteThemes) el("theme-" + theme).setAttribute("aria-pressed", String(theme === prefs.theme));
  updatePageTitle();
  renderAccessAvailability();
  for (const [node, key] of staticCopy) node.textContent = tr(key);
  renderDiagnosticCopy();
  for (const node of document.querySelectorAll("[data-label]")) node.setAttribute("aria-label", tr(node.dataset.label));
  el("open-settings").title = tr("Settings");
  el("open-command-guide").title = tr("Terminal commands");
  el("show-traffic").setAttribute("aria-checked", String(prefs.traffic));
  el("traffic-state").textContent = tr(prefs.traffic ? "On" : "Off");
  renderCaptureControl();
  try { localStorage.setItem("clusterium.display.v1", JSON.stringify(prefs)); } catch {}
  syncMapPreferences();
  if (el("terminal-scope").textContent) { syncPrompt(); syncComposer(); }
}
let settingRequestID = 0, settingRequest, settingTimer, settingReady = false, settingDraftDirty = false;
function settingStatus(message, error = false) {
  const node = el("settings-map-status");
  node.textContent = tr(message);
  node.dataset.error = String(error);
}
function mapSettingControls(enabled) {
  el("settings-map-draft").disabled = !enabled;
  for (const button of el("settings").querySelectorAll("[data-map-style], #settings-map-open, #settings-map-download, #settings-map-defaults, #settings-map-apply")) {
    button.disabled = !enabled;
  }
}
function requestMapSetting(action, payload = {}) {
  clearTimeout(settingTimer);
  const id = ++settingRequestID;
  settingRequest = { id, action };
  if (action === "read") settingStatus("Loading current mapping…");
  el("map").contentWindow?.postMessage({type:"clusterium:map-settings", id, action, ...payload}, location.origin);
  settingTimer = setTimeout(() => {
    if (settingRequest?.id !== id) return;
    settingRequest = undefined;
    mapSettingControls(settingReady);
    settingStatus("Map settings are unavailable. Close and reopen Settings to retry.", true);
  }, 4000);
}
function receiveMapSetting(data) {
  if (!settingRequest || settingRequest.id !== data.id) return;
  const action = settingRequest.action;
  settingRequest = undefined;
  clearTimeout(settingTimer);
  if (data.error && typeof data.error === "string") {
    settingStatus(data.error.slice(0, 250), true);
    mapSettingControls(settingReady);
    return;
  }
  if (action !== "defaults") committedMapExport = exportMapSettings(data.text, data.style);
  if (data.style === "simple" || data.style === "detailed") {
    for (const button of el("settings").querySelectorAll("[data-map-style]")) {
      button.setAttribute("aria-pressed", String(button.dataset.mapStyle === data.style));
    }
  }
  if ((action !== "style" || !settingDraftDirty) && typeof data.text === "string" && data.text.length <= 48000) {
    el("settings-map-draft").value = data.text;
    settingReady = true;
    settingDraftDirty = action === "defaults";
  }
  mapSettingControls(settingReady);
  settingStatus(action === "apply" ?
    (data.saved === false ? "Applied for this tab; browser storage is unavailable." : "Display settings applied.") : "");
}

const settingsPath = "/settings";
const accessPath = settingsPath + "/access";
let settingsPage = "";
const isAccessPage = () => settingsPage === accessPath;

const captureReportWindow = 60_000;
let captureSetting, captureRequest, captureReport, captureNotice = "";
let captureReportTimer, captureVersion, captureChangedAt = 0;

function clearCaptureReport() {
  clearTimeout(captureReportTimer);
  captureReport = undefined;
}

function renderCaptureControl() {
  const enabled = captureSetting?.enabled;
  el("capture-target").textContent = captureSetting ? tr(enabled ? "Requested: on" : "Requested: paused") : tr("Unknown");
  el("capture-feedback").textContent = tr(captureNotice);
  el("capture-change").textContent = tr(enabled ? "Pause capture" : "Resume capture");
  el("capture-question").textContent = tr(enabled ? "Pause traffic capture across the cluster?" : "Resume traffic capture across the cluster?");
  el("capture-change").hidden = !captureSetting || !el("capture-review").hidden;
  el("capture-refresh").disabled = Boolean(captureRequest);

  const report = captureReport;
  const counts = report ? fmtTime(report.at) + " · " + tr("Reporting nodes (last 60s)") + ": " +
    report.active + " " + tr("capturing") + ", " + report.paused + " " + tr("paused") + ", " +
    report.other + " " + tr("other") + ". " : "";
  el("capture-observed").textContent = captureSetting ? counts + tr("Cluster-wide status unverified.") : "";
}

// A heartbeat list is not a census. Never infer that all nodes applied a write.
async function recentCaptureReport(signal) {
  const response = await fetch("/api/v1/agents?limit=100", {
    method: "GET", signal: AbortSignal.any([signal, AbortSignal.timeout(5000)]),
    mode: "same-origin", credentials: "omit", cache: "no-store", redirect: "error",
  });
  if (!response.ok) return;
  const {items, total, offset} = await response.json();
  if (!Array.isArray(items) || items.length > 100 || total !== items.length || offset !== 0) return;

  const at = Date.now();
  const nodes = new Map();
  for (const agent of items) {
    const seen = Date.parse(agent.last_seen);
    if (typeof agent.node !== "string" || !agent.node.trim() ||
        !(seen > captureChangedAt && seen <= at && at - seen < captureReportWindow)) continue;
    const previous = nodes.get(agent.node);
    if (!previous || previous.seen < seen) nodes.set(agent.node, {seen, capability: agent.capability});
    else if (previous.seen === seen && previous.capability !== agent.capability) previous.capability = "unknown";
  }
  if (!nodes.size) return;

  let active = 0, paused = 0, oldest = at;
  for (const {capability, seen} of nodes.values()) {
    oldest = Math.min(oldest, seen);
    if (capability === "ebpf:cgroup_skb") active++;
    if (capability === "paused") paused++;
  }

  return {at, active, paused, other: nodes.size - active - paused, expiresAt: oldest + captureReportWindow};
}

function syncCaptureControl(allowed = admin) {
  captureRequest?.abort();
  clearCaptureReport();
  captureRequest = captureSetting = undefined;
  el("capture-review").hidden = true;
  el("capture-control").hidden = !privateView || !allowed || !settingsPage || isAccessPage();
  if (!el("capture-control").hidden) requestCaptureSetting();
}

async function requestCaptureSetting(change) {
  if (captureRequest || !privateView || !admin || el("capture-control").hidden) return;
  const active = new AbortController();
  captureRequest = active;
  clearCaptureReport();
  captureSetting = undefined;
  captureNotice = change ? "Saving…" : "Loading…";
  el("capture-review").hidden = true;
  renderCaptureControl();
  try {
    const response = change
      ? await request("/traffic-capture", active.signal, "PUT", JSON.stringify(change))
      : await request("/traffic-capture", active.signal);
    const result = await response.json();
    if (active.signal.aborted) return;
    if (typeof result?.enabled !== "boolean" || typeof result.resourceVersion !== "string" ||
        !result.resourceVersion || (change && result.enabled !== change.enabled)) throw new Error("Invalid capture setting");

    if (change || (captureVersion && captureVersion !== result.resourceVersion)) captureChangedAt = Date.now();
    captureVersion = result.resourceVersion;
    captureNotice = change ? "Request saved. Awaiting fresh reports. Refresh to check." : "";
    const report = change ? undefined : await recentCaptureReport(active.signal).catch(() => undefined);
    if (active.signal.aborted) return;

    captureSetting = result;
    captureReport = report;
    if (report) {
      // Expire the snapshot when the first included heartbeat ages out, without polling.
      captureReportTimer = setTimeout(() => {
        if (captureReport !== report) return;
        captureReport = undefined;
        captureNotice = "Reports expired. Refresh to check again.";
        renderCaptureControl();
      }, Math.max(0, report.expiresAt - Date.now()));
    }
  } catch (error) {
    if (active.signal.aborted) return;
    if (error.status === 401) { loseViewer(); return; }
    if (error.status === 409) captureNotice = "Another change was saved first. Refresh and review it before retrying.";
    else captureNotice = change ? "Change not confirmed. Refresh before retrying." : "Capture control is unavailable or not configured.";
  } finally {
    if (captureRequest === active) {
      captureRequest = undefined;
      renderCaptureControl();
    }
  }
}

el("capture-refresh").onclick = () => requestCaptureSetting();
el("capture-change").onclick = () => {
  if (!captureSetting || captureRequest) return;
  el("capture-review").hidden = false;
  renderCaptureControl();
  el("capture-cancel").focus();
};
el("capture-cancel").onclick = () => {
  el("capture-review").hidden = true;
  renderCaptureControl();
  el("capture-change").focus();
};
el("capture-confirm").onclick = () => {
  if (!captureSetting || el("capture-review").hidden) return;
  return requestCaptureSetting({enabled: !captureSetting.enabled, resourceVersion: captureSetting.resourceVersion});
};

function updatePageTitle() {
  const label = isAccessPage() ? "Users & Access" : "General";
  document.title = settingsPage ? tr(label) + " · " + tr("Settings") + " · Clusterium" : "Clusterium";
  el("settings-title").textContent = tr(label);
  el("settings-summary").textContent = tr(isAccessPage()
    ? "Manage user accounts, access keys, and app tokens according to your permissions."
    : "Configure how Clusterium looks and how the map displays your cluster.");
}

function renderAccessAvailability() {
  const allowed = keyManagement || accountSession?.manage || accountSession?.passwordSession;
  el("settings-access-empty").hidden = !isAccessPage() || allowed === true;
  el("settings-access-empty-title").textContent = tr(viewer ? "No access settings for this session" : "Sign in to manage access");
  el("settings-access-empty-description").textContent = tr(viewer
    ? "Viewer and scoped-key sessions only have the access already granted to them."
    : "Access controls depend on the permissions of your signed-in account.");
  el("settings-access-sign-in").hidden = viewer;
}

const settingsSectionLinks = [...el("settings-section-links").querySelectorAll("[data-settings-section]")];

function renderSettingsSection() {
  const section = location.pathname === settingsPath ? location.hash.slice(1) : "";
  for (const link of settingsSectionLinks) {
    const active = link.dataset.settingsSection === section;
    link.setAttribute("aria-current", active ? "location" : "false");
    if (active) {
      const target = el(section);
      target.scrollIntoView({block: "start"});
      target.focus({preventScroll: true});
    }
  }
}

function renderSettingsPage() {
  const settings = el("settings");
  const path = location.pathname;
  const page = path === settingsPath || path === accessPath ? path : "";
  const open = Boolean(page);
  el("workspace").hidden = open;
  el("workspace-tools").hidden = open;
  el("terminal-dock").hidden = open;
  el("close-settings").hidden = !open;
  if (settingsPage === page) {
    renderSettingsSection();
    return;
  }

  const wasOpen = Boolean(settingsPage);
  settingsPage = page;
  settings.hidden = !open;
  el("settings-general-page").hidden = isAccessPage();
  el("settings-access-page").hidden = !isAccessPage();
  el("settings-general-link").setAttribute("aria-current", isAccessPage() ? "false" : "page");
  el("settings-access-link").setAttribute("aria-current", isAccessPage() ? "page" : "false");
  updatePageTitle();
  renderAccessAvailability();
  syncSettingsExport();
  syncKeyPanel();
  renderAccountSettings();
  syncCaptureControl();
  if (!open) {
    clearTimeout(settingTimer);
    settingRequest = undefined;
    el("open-settings").focus();
    return;
  }
  el("account").open = false;
  settings.scrollTop = 0;
  el("settings-title").focus();
  renderSettingsSection();
  if (!wasOpen) {
    committedMapExport = undefined;
    settingReady = false;
    settingDraftDirty = false;
    mapSettingControls(false);
    requestMapSetting("read");
  }
}

for (const [id, path] of [["settings-general-link", settingsPath], ["settings-access-link", accessPath]]) {
  const link = el(id);
  link.href = path + location.search;
  link.onclick = event => {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    if (location.pathname === path) return;
    const workspaceDepth = history.state?.workspaceDepth;
    history.pushState(workspaceDepth ? {workspaceDepth: workspaceDepth + 1} : null, "", path + location.search);
    renderSettingsPage();
  };
}
for (const link of settingsSectionLinks) {
  const path = settingsPath + location.search + "#" + link.dataset.settingsSection;
  link.href = path;
  link.onclick = event => {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    const depth = history.state?.workspaceDepth;
    if (location.pathname === settingsPath) history.replaceState(history.state, "", path);
    else history.pushState(depth ? {workspaceDepth: depth + 1} : null, "", path);
    renderSettingsPage();
  };
}

el("open-settings").onclick = () => {
  history.pushState({workspaceDepth: 1}, "", settingsPath + location.search);
  renderSettingsPage();
};
el("close-settings").onclick = () => {
  const depth = history.state?.workspaceDepth;
  if (depth === 1) {
    history.back();
    return;
  }
  if (depth > 1) {
    history.go(-depth);
    return;
  }

  history.replaceState(null, "", "/" + (location.search || "?mode=guest"));
  renderSettingsPage();
};
window.addEventListener("popstate", renderSettingsPage);

for (const theme of websiteThemes) el("theme-" + theme).onclick = () => {
  prefs.theme = theme;
  updatePreferences();
};

for (const button of el("settings").querySelectorAll("[data-map-style]")) {
  button.onclick = () => requestMapSetting("style", {style:button.dataset.mapStyle});
}
el("settings-map-defaults").onclick = () => requestMapSetting("defaults");
el("settings-map-apply").onclick = () => {
  mapSettingControls(false);
  requestMapSetting("apply", {text:el("settings-map-draft").value});
};
el("settings-map-draft").oninput = () => { settingDraftDirty = true; };
el("settings-map-open").onclick = () => el("settings-map-file").click();
el("settings-map-file").onchange = async () => {
  const file = el("settings-map-file").files[0];
  el("settings-map-file").value = "";
  if (!file) return;
  if (file.size > 48000) { settingStatus("Configuration is too large", true); return; }
  try {
    const body = await file.text();
    if (!el("settings").hidden) { el("settings-map-draft").value = body; settingDraftDirty = true; }
  } catch { settingStatus("Could not read the JSON file.", true); }
};
el("settings-map-download").onclick = () => {
  const url = URL.createObjectURL(new Blob([el("settings-map-draft").value], {type:"application/json"}));
  const anchor = node("a", "");
  anchor.href = url;
  anchor.download = "clusterium-display.json";
  document.body.append(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
};
el("language").value = prefs.language;
el("language").onchange = () => {
  prefs.language = el("language").value === "vi" ? "vi" : "en";
  updatePreferences();
  updateShareMode();
  for (const label of el("access-keys").querySelectorAll("[data-key-copy]")) label.textContent = tr(label.dataset.keyCopy);
  for (const label of el("settings").querySelectorAll("[data-account-copy]")) label.textContent = tr(label.dataset.accountCopy);
  updateAccountMenu();
  renderNamespaceOptions();
  if (logAccess) installLogControls(logAccess);
  updateMode(expiry ? new Date(expiry).toISOString() : undefined);
};
el("show-traffic").onclick = () => { prefs.traffic = !prefs.traffic; updatePreferences(); };

const shareDialog = el("share-dialog");
function updateShareMode() {
  const viewLogs = el("share-mode").value === "viewer";
  const link = new URL("/", location.origin);
  if (viewLogs) link.pathname = "/sign-in";
  else link.searchParams.set("share", "view");
  el("share-url").value = link.href;
  el("open-selected-mode").href = link.href;
  el("share-description").textContent = tr(viewLogs
    ? "Sign in with an approved Viewer account to read Pod logs. This link does not grant permission."
    : "Anyone with this link can view the public map. No logs or control.");
  el("share-status").textContent = "";
}
el("share-mode").onchange = updateShareMode;
el("open-share").onclick = () => {
  el("share-mode").value = privateView ? "viewer" : "guest";
  updateShareMode();
  shareDialog.showModal();
};
el("close-share").onclick = () => shareDialog.close();
el("copy-share").onclick = async () => {
  try {
    await navigator.clipboard.writeText(el("share-url").value);
    el("share-status").textContent = tr("Link copied.");
  } catch {
    el("share-url").focus();
    el("share-url").select();
    el("share-status").textContent = tr("Select and copy the link above.");
  }
};

const node = (tag, text) => {
  const element = document.createElement(tag);
  element.textContent = text;
  return element;
};
const segment = encodeURIComponent;
const fmtTime = timestamp => new Date(timestamp).toLocaleTimeString(prefs.language === "vi" ? "vi-VN" : "en");
const statusOf = pod => pod.pod_failure || pod.phase || tr("Unknown");
const containers = pod => Array.isArray(pod.containers) ? pod.containers : [];
const readyCount = pod => {
  const list = containers(pod);
  return list.length ? list.filter(c => c.ready).length + "/" + list.length : "—";
};
const restarts = pod => {
  const list = containers(pod);
  return list.length && list.every(c => Number.isSafeInteger(c.restarts)) ? list.reduce((n,c) => n + c.restarts, 0) : "—";
};
const podPath = ns => "/namespaces/" + segment(ns) + "/pods";
const namespaceName = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;
const scope = () => mapNamespace;
let mapNamespace = "", publicNamespaces = [], viewerNamespaces = [];
let items = [];
let current, inventoryRequest, logRequest, challengeRequest;
let viewer = false, admin = false, logAccess, viewerTimer, scopedPermissions;
const extraReads = ["deployments", "services", "events"];
const mayRead = resource => admin || scopedPermissions?.has(resource);
let expiry = 0, expiryTimer, canUnlock = false, truncated = false;

function setNotice(message, error = false) {
  el("notice").textContent = message;
  el("notice").dataset.error = String(error);
}

function errorMessage(error) {
  switch (error.status) {
    case 401: return "Authentication required. Sign in again if the session expired.";
    case 403: return "Access denied for this identity or namespace.";
    case 404: return "Resource not found. Refresh the inventory.";
    case 409: return "Pod changed. Refresh and select it again.";
    case 429: return "Rate limit reached. Try again later.";
    default: return error.name === "TimeoutError" ? tr("Request timed out.") : tr("Request failed. Check your connection and retry.");
  }
}

function request(path, signal, method = "GET", body) {
  return consoleFetch("/ops/private-console/v1" + path, signal, method, body);
}
async function consoleFetch(url, signal, method, body) {
  const headers = { "X-Clusterium-Console": "1" };
  if (body) headers["Content-Type"] = "application/json";
  const response = await fetch(url, {
    method, signal: AbortSignal.any([signal, AbortSignal.timeout(15000)]),
    headers, cache: "no-store", credentials: "same-origin", redirect: "error",
    mode: "same-origin", referrerPolicy: "same-origin", body,
  });
  if (!response.ok) {
    const error = new Error("Request failed");
    error.status = response.status;
    error.actionError = response.headers?.get("X-Clusterium-Action-Error");
    throw error;
  }
  return response;
}


let accountSession, accountRequest, managedTokenUser;
const accountAuthPath = "/ops/auth/account";
const accountPanels = ["console-users", "account-access", "account-tokens", "account-issued"];
const accountScopeSlots = ["user-namespaces", "user-permissions"];

function accountCopy(target, text) {
  target.dataset.accountCopy = text;
  target.textContent = tr(text);
}

function accountStatus(message = "", error = false) {
  const status = el("account-status");
  accountCopy(status, message);
  status.dataset.error = String(error);
}

function clearAccountSecret() {
  el("account-issued").hidden = true;
  el("account-secret").textContent = "";
}

function clearPasswordDraft() {
  el("current-password").value = "";
  el("new-password").value = "";
}

function clearAccountSettings() {
  accountRequest?.abort();
  accountRequest = undefined;
  managedTokenUser = undefined;
  clearAccountSecret();
  for (const id of accountPanels) {
    el(id).hidden = true;
    el(id).disabled = false;
  }
  clearPasswordDraft();
  for (const id of ["new-username", "app-token-name"]) el(id).value = "";
  el("app-token-hours").value = "24";
  el("account-username").value = "";
  el("password-settings").open = false;
  el("user-role").value = "member";
  el("user-role-settings").hidden = true;
  updateUserScope();
  el("user-create").hidden = true;
  el("token-create").hidden = true;
  el("token-owner-name").textContent = "";
  for (const id of [...accountScopeSlots, "user-list", "token-list"]) el(id).replaceChildren();
  accountStatus();
}

function updateAccountMenu() {
  const caption = accountSession?.passwordSession ? "Account" : "Viewer";
  el("account-caption").textContent = tr(caption);
  const summary = el("account").querySelector("summary");
  summary.dataset.label = caption + " menu";
  summary.setAttribute("aria-label", tr(summary.dataset.label));
}

function tokenSettingsPath() {
  if (accountSession?.manage && managedTokenUser) return "/users/" + managedTokenUser.id + "/tokens";
  if (accountSession?.ownTokens) return "/account/tokens";
}

function syncTokenPanel() {
  el("account-tokens").hidden = !tokenSettingsPath();
  el("token-owner").hidden = !managedTokenUser;
  el("token-owner-name").textContent = managedTokenUser?.username || "";
}

function renderAccountSettings(tokenUser) {
  clearAccountSettings();
  if (!accountSession || !isAccessPage()) return;
  if (accountSession.manage) managedTokenUser = tokenUser;
  el("console-users").hidden = !accountSession.manage;
  el("account-access").hidden = !accountSession.passwordSession;
  el("account-username").value = accountSession.name;
  syncTokenPanel();
  loadAccountSettings();
}

function revealAccountSecret(value, appToken) {
  if (typeof value !== "string" || !/^[a-f0-9]{64}$/.test(value)) throw new Error("Invalid credential");
  el("console-users").hidden = true;
  el("account-access").hidden = true;
  el("account-tokens").hidden = true;
  el("account-issued").hidden = false;
  accountCopy(el("account-secret-heading"), appToken ? "New app token" : "Single-use account code");
  accountCopy(el("account-secret-instructions"), appToken
    ? "Copy this token now. It cannot be shown again."
    : "Copy this code now and share it privately with the username. At /sign-in, choose “Use an enrollment code.” The code cannot be shown again.");
  el("account-secret").textContent = value;
  el("account-secret").focus();
}

function confirmAccountAction(title, warning, submit, action, nameID) {
  const detail = document.createElement("details");
  const summary = document.createElement("summary");
  const message = document.createElement("p");
  const button = document.createElement("button");
  summary.setAttribute("aria-describedby", nameID);
  accountCopy(summary, title);
  accountCopy(message, warning);
  accountCopy(button, submit);
  button.type = "button";
  button.onclick = action;
  detail.append(summary, message, button);
  return detail;
}

function accountItem(row, prefix) {
  const isUser = prefix === "user";
  const isOwner = isUser && row.role === "owner";
  const item = document.createElement("li");
  const name = node("strong", isUser ? row.username : row.name);
  name.id = prefix + "-" + row.id;
  const role = node("small", "");
  if (isUser) accountCopy(role, isOwner ? "Owner" : "Member");
  const state = node("small", "");
  if (isUser) accountCopy(state, row.active ? "Active" : "Awaiting password setup");
  const scope = node("small", [row.namespaces?.join(", "), row.permissions?.join(", "),
    row.expiresAt ? tr("Expires") + ": " + new Date(row.expiresAt).toLocaleString(prefs.language) : "",
  ].filter(Boolean).join(" · "));
  item.append(name);
  if (isUser) item.append(role, state);
  item.append(scope);
  if (isUser && (!isOwner || accountSession.deviceOwner)) {
    item.append(confirmAccountAction(row.active ? "Reset password" : "Get new enrollment code", row.active
      ? "Reset this password? This ends the user’s sessions."
      : "Issue a new code and invalidate the old one?", "Confirm reset", () => changeAccountAccess("resetUser", {id:row.id}), name.id));
  }
  if (!isOwner) {
    item.append(confirmAccountAction("Revoke", isUser ? "Revoke this user and end their access?" : "Revoke this token and end its sessions?",
      "Confirm revocation", () => changeAccountAccess(isUser ? "revokeUser" : "revokeToken", {id:row.id}), name.id));
  }
  if (isUser && row.role === "member" && row.active === true && /^[a-f0-9]{64}$/.test(row.id)) {
    const manage = document.createElement("button");
    manage.type = "button";
    manage.setAttribute("aria-describedby", name.id);
    accountCopy(manage, "Manage tokens");
    manage.onclick = () => renderAccountSettings({id:row.id, username:row.username});
    item.append(manage);
  }
  return item;
}

function unpackAccountSettings(data, prefix) {
  if (!Array.isArray(data.items)) throw new Error("Invalid access settings");
  if (prefix === "user") {
    const permissions = data.permissions.filter(value => Object.hasOwn(permissionLabels, value));
    if (!Array.isArray(data.namespaces) || !permissions.includes("pods")) throw new Error("Invalid scope");
    showChoices("user-namespaces", data.namespaces);
    showChoices("user-permissions", permissions, true);
    if (data.items.some(row => !["owner", "member"].includes(row.role) || typeof row.active !== "boolean" || !/^[a-f0-9]{64}$/.test(row.id))) {
      throw new Error("Invalid user record");
    }
    el("user-role-settings").hidden = !accountSession.deviceOwner || data.items.some(row => row.role === "owner");
    if (managedTokenUser && !data.items.some(row => row.id === managedTokenUser.id && row.role === "member" && row.active)) {
      managedTokenUser = undefined;
      syncTokenPanel();
    }
    updateUserScope();
  }
  const list = el(prefix + "-list");
  if (data.items.length) list.replaceChildren(...data.items.map(row => accountItem(row, prefix)));
  else {
    const empty = document.createElement("li");
    accountCopy(empty, prefix === "user" ? "No named users." : "No app tokens.");
    list.replaceChildren(empty);
  }
  el(prefix + "-create").hidden = prefix === "user" && !data.namespaces.length;
}

async function accountWork(run, failed, passwordChange = false) {
  if (accountRequest || !isAccessPage() || !accountSession) return;
  const controller = new AbortController();
  accountRequest = controller;
  for (const id of accountPanels) el(id).disabled = true;
  accountStatus("Loading…");
  try {
    await run(controller.signal);
  } catch (error) {
    if (controller.signal.aborted) return;
    if (error.status === 401 && !passwordChange) { loseViewer(); return; }
    accountStatus(failed(error), true);
  } finally {
    if (accountRequest === controller) {
      accountRequest = undefined;
      for (const id of accountPanels) el(id).disabled = false;
    }
  }
}

function accountReadScopes() {
  const checked = id => [...el(id).querySelectorAll("input:checked")].map(input => input.value);
  const namespaces = checked("user-namespaces");
  if (!namespaces.length) { accountStatus("Choose a namespace.", true); return; }
  return {namespaces, permissions:checked("user-permissions")};
}

function enrollingOwner() {
  return !el("user-role-settings").hidden && el("user-role").value === "owner";
}

function updateUserScope() {
  const owner = enrollingOwner();
  el("user-scope-choices").hidden = owner;
  el("user-owner-help").hidden = !owner;
}

el("user-role").onchange = updateUserScope;
el("user-create").onsubmit = event => {
  event.preventDefault();
  if (!accountSession?.manage || el("user-create").hidden) return;
  const owner = enrollingOwner();
  const access = owner ? {namespaces:[], permissions:[]} : accountReadScopes();
  if (!access) return;
  return changeAccountAccess("createUser", {username:el("new-username").value, owner, ...access});
};
el("token-create").onsubmit = event => {
  event.preventDefault();
  if (!tokenSettingsPath() || el("token-create").hidden) return;
  return changeAccountAccess("createToken", {name:el("app-token-name").value, ttlHours:el("app-token-hours").valueAsNumber});
};
el("password-change").onsubmit = event => {
  event.preventDefault();
  if (!accountSession?.passwordSession) return;
  const currentPassword = el("current-password").value;
  const newPassword = el("new-password").value;
  if (new TextEncoder().encode(newPassword).length < 15) {
    accountStatus("Password must contain at least 15 UTF-8 bytes.", true);
    return;
  }
  clearPasswordDraft();
  return changeAccountAccess("changePassword", {currentPassword, password:newPassword});
};
el("password-settings").ontoggle = () => {
  if (!el("password-settings").open) clearPasswordDraft();
};
el("copy-account-secret").onclick = async () => {
  const secret = el("account-secret").textContent;
  if (!secret || el("account-issued").hidden) return;
  let copied = false;
  try { await navigator.clipboard.writeText(secret); copied = true; } catch {}
  if (el("account-secret").textContent === secret) accountStatus(copied ? "Copied." : "Select and copy the value manually.", !copied);
};
el("dismiss-account-secret").onclick = () => renderAccountSettings(managedTokenUser);
el("close-member-tokens").onclick = () => renderAccountSettings();


function loadAccountSettings() {
  if (!accountSession?.manage && !tokenSettingsPath()) return;
  return accountWork(async signal => {
    if (accountSession.manage) {
      const users = await (await request("/users", signal)).json();
      if (signal.aborted) return;
      unpackAccountSettings(users, "user");
    }
    const path = tokenSettingsPath();
    if (path) {
      const tokens = await (await request(path, signal)).json();
      if (signal.aborted) return;
      unpackAccountSettings(tokens, "token");
    }
    if (!signal.aborted) accountStatus();
  }, () => "Could not load access settings. Reopen Settings to retry.");
}

const accountOperations = {
  createUser: ["/users", "POST"],
  resetUser: ["/users/reset", "POST"],
  revokeUser: ["/users", "DELETE"],
  createToken: [null, "POST"],
  revokeToken: [null, "DELETE"],
  changePassword: ["/account/password", "PUT"],
};

function changeAccountAccess(operation, data) {
  const [route, method] = accountOperations[operation];
  const path = route ?? tokenSettingsPath();
  if (!path) return;
  return accountWork(async signal => {
    const response = await request(path, signal, method, JSON.stringify(data));
    if (signal.aborted) return;
    if (operation === "createUser" || operation === "resetUser" || operation === "createToken") {
      const result = await response.json();
      if (signal.aborted) return;
      accountStatus();
      revealAccountSecret(operation === "createToken" ? result.key : result.code, operation === "createToken");
    } else if (operation === "changePassword") {
      loseViewer();
      location.replace("/sign-in?method=account");
    } else {
      renderAccountSettings(managedTokenUser);
    }
  }, error => {
    if (operation === "changePassword" && error.status === 401) return "Could not verify the current password. Check it or sign in again.";
    return [400, 403, 409].includes(error.status)
      ? "Check the name, selected access, or password and try again."
      : "Result unknown. Reopen Settings to check before retrying.";
  }, operation === "changePassword");
}

const permissionLabels = {pods:"Pods (required)", logs:"Pod logs", events:"Events", services:"Services", deployments:"Deployments"};
let keyManagement = false, keyRequest;

function keyStatus(message = "", error = false) {
  el("keys-note").dataset.keyCopy = message;
  el("keys-note").textContent = tr(message);
  el("keys-note").dataset.error = String(error);
}

function syncKeyPanel() {
  keyRequest?.abort();
  keyRequest = undefined;
  el("issued-value").textContent = "";
  el("key-issued").hidden = true;
  keyStatus();
  el("access-keys").hidden = !keyManagement || !isAccessPage();
  el("key-grant").hidden = true;
  el("access-keys").disabled = false;
  el("key-metadata").hidden = false;
  el("key-name").value = "";
  el("key-hours").value = "24";
  for (const slot of ["key-list", "key-scopes", "key-permissions"]) el(slot).replaceChildren();
  if (!el("access-keys").hidden) manageKeys("GET");
}

function showChoices(slot, values, permissions = false) {
  for (const value of values) {
    const label = document.createElement("label");
    const input = document.createElement("input");
    input.type = "checkbox";
    input.value = value;
    input.checked = permissions && value === "pods";
    input.disabled = input.checked;
    const caption = node("span", permissions ? tr(permissionLabels[value]) : value);
    if (permissions) caption.dataset.keyCopy = permissionLabels[value];
    label.append(input, caption);
    el(slot).append(label);
  }
}

function showKeyItem(item) {
  const row = document.createElement("li");
  const name = node("strong", item.name);
  const detail = document.createElement("small");
  detail.textContent = [item.namespaces.join(", "), item.permissions.join(", "),
    tr("Expires") + ": " + new Date(item.expiresAt).toLocaleString(prefs.language)].join(" · ");
  const confirm = document.createElement("details");
  const summary = node("summary", tr("Revoke"));
  summary.dataset.keyCopy = "Revoke";
  name.id = "key-" + item.id;
  summary.setAttribute("aria-describedby", name.id);
  const warning = node("p", tr("Revoke this key and end its sessions?"));
  const revoke = node("button", tr("Confirm revocation"));
  warning.dataset.keyCopy = "Revoke this key and end its sessions?";
  revoke.dataset.keyCopy = "Confirm revocation";
  revoke.type = "button";
  revoke.onclick = () => manageKeys("DELETE", {id:item.id});
  confirm.append(summary, warning, revoke);
  row.append(name, detail, confirm);
  el("key-list").append(row);
}

function showKeyList(data) {
  const permissions = data.permissions.filter(permission => Object.hasOwn(permissionLabels, permission));
  if (!permissions.includes("pods") || !Array.isArray(data.items) || !data.namespaces.length) throw new Error("Invalid key scope");
  showChoices("key-scopes", data.namespaces);
  showChoices("key-permissions", permissions, true);
  for (const item of data.items) showKeyItem(item);
  el("key-grant").hidden = false;
  keyStatus(data.items.length ? "" : "No active keys.");
}

async function manageKeys(method, payload) {
  if (keyRequest || !keyManagement || el("access-keys").hidden) return;
  const task = new AbortController();
  keyRequest = task;
  el("access-keys").disabled = true;
  keyStatus("Loading…");
  try {
    const response = await request("/keys", task.signal, method, JSON.stringify(payload));
    const data = response.status === 204 ? null : await response.json();
    if (task.signal.aborted) return;
    if (method === "GET") {
      showKeyList(data);
    } else if (method === "POST") {
      if (typeof data.key !== "string" || !/^[0-9a-f]{64}$/.test(data.key)) throw new Error("Invalid key");
      el("key-grant").hidden = true;
      el("key-issued").hidden = false;
      el("issued-value").textContent = data.key;
      el("key-metadata").hidden = true;
      keyStatus();
    } else {
      keyRequest = undefined;
      syncKeyPanel();
    }
  } catch (error) {
    if (task.signal.aborted) return;
    if (error.status === 401 || error.status === 403) {
      loseViewer();
      return;
    }
    if (method === "GET") keyStatus("Cannot load keys. Reopen Settings to retry.", true);
    else if (error.status === 400 || error.status === 409) keyStatus("Check the key name and permissions.", true);
    else keyStatus("Result unknown. Reopen Settings and check the active keys before retrying.", true);
  } finally {
    if (keyRequest === task) {
      keyRequest = undefined;
      el("access-keys").disabled = false;
      if (!el("key-issued").hidden) el("issued-value").focus();
    }
  }
}

el("key-grant").onsubmit = event => {
  event.preventDefault();
  if (el("key-grant").hidden) return;
  const checked = id => [...el(id).querySelectorAll("input:checked")].map(input => input.value);
  const namespaces = checked("key-scopes");
  if (!namespaces.length) {
    keyStatus("Choose a namespace.", true);
    return;
  }

  return manageKeys("POST", {
    name:el("key-name").value.trim(), ttlHours:Number(el("key-hours").value),
    namespaces, permissions:checked("key-permissions"),
  });
};
el("dismiss-key").onclick = syncKeyPanel;
el("copy-key").onclick = async () => {
  if (el("key-issued").hidden) return;
  try {
    await navigator.clipboard.writeText(el("issued-value").textContent);
    if (!el("key-issued").hidden) keyStatus("Key copied.");
  } catch {
    if (!el("key-issued").hidden) keyStatus("Select and copy the key manually.", true);
  }
};

function updateMode(until) {
  clearTimeout(expiryTimer);
  const end = Date.parse(until);
  expiry = Number.isFinite(end) && end > Date.now() ? end : 0;
  el("mode").dataset.unlocked = String(Boolean(expiry));
  el("mode").textContent = admin ? tr("Admin") : expiry ? tr("Control verified until ") + fmtTime(expiry) + tr(" · writes disabled") : tr("View mode");
  el("control").disabled = admin || !canUnlock && !expiry;
  el("control").textContent = expiry ? tr("Lock") : tr("Unlock control");
  el("control").title = canUnlock || expiry ? "No cluster write actions are enabled." : "Control mode has not been configured.";
  if (expiry) expiryTimer = setTimeout(() => updateMode(), Math.max(1, expiry - Date.now()));
  syncSettingsExport();
}

function dismissChallenge() {
  el("control-password").value = "";
  el("control-error").textContent = "";
  el("challenge").close();
}
el("cancel").onclick = dismissChallenge;
el("challenge").oncancel = event => {
  event.preventDefault();
  if (!challengeRequest) dismissChallenge();
};
el("control").onclick = async () => {
  if (!expiry) {
    el("challenge").showModal();
    el("control-user").focus();
    return;
  }
  el("control").disabled = true;
  try {
    await request("/control", new AbortController().signal, "DELETE");
    updateMode();
  } catch {
    el("control").disabled = false;
    setNotice("Could not confirm lock. Retry or wait for session expiry.", true);
  }
};
el("unlock").onsubmit = async event => {
  event.preventDefault();
  const username = el("control-user").value;
  const password = el("control-password").value;
  el("control-password").value = "";
  if (!canUnlock || !username || !password || challengeRequest) return;
  const active = new AbortController();
  challengeRequest = active;
  for (const id of ["cancel","verify","control-user","control-password"]) el(id).disabled = true;
  el("control-error").textContent = "";
  try {
    const response = await request("/control", active.signal, "POST", JSON.stringify({ username, password }));
    const result = await response.json();
    if (result.authenticated !== true || !(Date.parse(result.expiresAt) > Date.now())) throw new Error("Invalid expiry");
    updateMode(result.expiresAt);
    dismissChallenge();
  } catch (error) {
    el("control-error").textContent = error.status === 401 ? tr("Invalid username or password.") : errorMessage(error);
  } finally {
    challengeRequest = undefined;
    for (const id of ["cancel","verify","control-user","control-password"]) el(id).disabled = false;
    if (el("challenge").open) el("control-user").focus();
  }
};

let logRows = [], logMatches = [], activeLogMatch = -1, logText = "";
let logStatus = {key: "idle"}, logExpanded = false;

function renderDiagnosticCopy() {
  for (const label of document.querySelectorAll("[data-diagnostic]")) {
    label.textContent = diagnostic(label.dataset.diagnostic);
  }
  for (const label of document.querySelectorAll("[data-diagnostic-label]")) {
    label.setAttribute("aria-label", diagnostic(label.dataset.diagnosticLabel));
  }
  el("blank").querySelector("p").textContent = diagnostic(logAccess ? "pickLogs" : "pick");
  for (const [id, key] of [["toggle-side", "logs"], ["show-logs", "logs"], ["load", "load"]]) {
    const button = el(id);
    if (button) button.textContent = diagnostic(key);
  }
  el("toggle-side")?.setAttribute("aria-label", diagnostic(el("side").hidden ? "show" : "hide"));
  el("expand-log").lastElementChild.textContent = diagnostic(logExpanded ? "restore" : "expand");
  if (current) renderPodOverview(current);
  renderLogStatus();
  renderLogMatches();
}

function renderLogStatus() {
  const {key, time, truncated, unnumbered} = logStatus;
  const text = diagnostic(key);
  el("log-empty").textContent = text;
  el("log-note").textContent = key === "idle" ? diagnostic("onDemand") : [
    time ? text + " · " + fmtTime(time) : text,
    truncated ? diagnostic("truncated") : "",
    unnumbered ? diagnostic("unnumbered") : "",
  ].filter(Boolean).join(" · ");
}

function renderLogMatches() {
  const searching = !el("find-log").disabled && Boolean(el("find-log").value);
  el("log-matches").textContent = logMatches.length ? (activeLogMatch + 1) + " / " + logMatches.length
    : searching ? diagnostic("noMatches") : "";
}


function moveLogMatch(index) {
  logMatches[activeLogMatch]?.removeAttribute("data-current");
  activeLogMatch = index;
  const row = logMatches[index];
  if (row) {
    row.dataset.current = "true";
    const viewport = el("lines");
    const rowTop = row.getBoundingClientRect().top;
    viewport.scrollTop += rowTop - viewport.getBoundingClientRect().top - (el("log-table").hidden ? 12 : 40);
  }
  renderLogMatches();
}

function findLogLines() {
  for (const row of logMatches) {
    row.removeAttribute("data-match");
    row.removeAttribute("data-current");
  }
  activeLogMatch = -1;
  const query = el("find-log").value.toLowerCase();
  logMatches = query
    ? logRows.filter(({row, text}) => text.toLowerCase().includes(query) || row.textContent.toLowerCase().includes(query))
      .map(({row}) => row)
    : [];
  for (const row of logMatches) row.dataset.match = "true";
  el("log-back").disabled = el("log-next").disabled = !logMatches.length;
  if (logMatches.length) moveLogMatch(0);
  else renderLogMatches();
}

const logTimestamp = /^\d{4}-\d{2}-\d{2}[T ](\d{2}:\d{2}:\d{2})(\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?/;
const numericLogLevels = new Map([[10, "TRACE"], [20, "DEBUG"], [30, "INFO"], [40, "WARN"], [50, "ERROR"], [60, "FATAL"]]);
const logLevel = /^(TRACE|DEBUG|INFO(?:RMATION(?:AL)?)?|NOTICE|WARN(?:ING)?|ERR(?:OR)?|FATAL|PANIC|CRIT(?:ICAL)?)$/i;

function parseLogLine(line) {
  const prefixed = logTimestamp.exec(line);
  const body = prefixed && /\s/.test(line.charAt(prefixed[0].length))
    ? line.slice(prefixed[0].length).trimStart()
    : line;
  let time = body === line ? "" : prefixed[0];
  let level = "", message = body;
  if (/^\s*\{/.test(body)) {
    // Read only known scalar fields, never treat arbitrary JSON as DOM markup.
    // Malformed/truncated JSON and structured entries without a message still
    // show their original content. Raw view keeps every field of parsed entries.
    try {
      const entry = JSON.parse(body);
      const field = (...keys) => keys.map(key => entry[key]).find(value => typeof value === "string" && value.trim()) || "";
      const entryTime = field("time", "timestamp", "ts", "@timestamp");
      if (!time && logTimestamp.exec(entryTime)?.[0] === entryTime) time = entryTime;
      if (!time && Number.isSafeInteger(entry.time) && entry.time >= 1e12 && entry.time < 1e13) {
        time = new Date(entry.time).toISOString();
      }
      level = logLevel.exec(field("level", "severity", "levelname", "log.level").trim())?.[1]
        || numericLogLevels.get(entry.level) || "";
      message = field("message", "msg", "log") || body;
    } catch { /* Invalid JSON is a plain log line. */ }
  } else {
    const prefixedLevel = /^(?:\[([a-z]+)\]|([A-Z]+))(?=\s|:|$)/i.exec(body);
    const token = prefixedLevel?.[1] || prefixedLevel?.[2] || "";
    if ((prefixedLevel?.[1] || token === token.toUpperCase()) && logLevel.test(token)) {
      level = token;
      message = body.slice(prefixedLevel[0].length).replace(/^:?\s*/, "") || body;
    }
  }
  return {time, level: level.toUpperCase(), message};
}

function renderLogRow(text, line, raw) {
  if (raw) {
    const row = node("span", text + (line.end ? "\n" : ""));
    row.className = "log-raw-line";
    return row;
  }
  const {time, level, message} = parseLogLine(text);
  const row = document.createElement("div");
  row.className = "log-line";
  row.setAttribute("role", "row");
  const number = node("span", String(line.number));
  number.className = "log-line-number";
  const clock = time ? logTimestamp.exec(time) : null;
  const timeCell = node("time", clock ? clock[1] + (clock[2]?.slice(0, 4) || "") : "—");
  timeCell.className = "log-time";
  if (time) {
    timeCell.title = time;
    timeCell.dateTime = time;
  }
  const levelCell = node("span", level || "—");
  levelCell.className = "log-level";
  if (/^WARN/.test(level)) row.dataset.level = "warn";
  else if (/^(?:ERR|FATAL|PANIC|CRIT)/.test(level)) row.dataset.level = "error";
  const messageCell = node("span", message);
  messageCell.className = "log-message";
  for (const cell of [number, timeCell, levelCell, messageCell]) {
    cell.setAttribute("role", "cell");
    row.append(cell);
  }
  return row;
}

function showLogText(text) {
  logText = text;
  const viewport = el("lines");
  viewport.hidden = !text;
  el("log-empty").hidden = Boolean(text);
  if (!text) return false;

  let lines = text.split("\n");
  const trailingNewline = text.endsWith("\n");
  if (trailingNewline) lines.pop();
  // Respect the returned byte cap, but avoid creating excess DOM nodes if
  // an upstream ignores the endpoint's tail limit.
  const unnumbered = lines.length > 256;
  const raw = el("raw-log").checked || unnumbered;
  el("log-table").hidden = raw;
  el("log-raw-output").hidden = !raw;
  el("raw-log").disabled = unnumbered;
  el("log-body").replaceChildren();
  el("log-raw-output").replaceChildren();
  logRows = [];
  logMatches = [];
  activeLogMatch = -1;
  if (unnumbered) {
    el("log-raw-output").textContent = text;
  } else {
    logRows = lines.map((source, i) => {
      const end = i < lines.length - 1 || trailingNewline;
      const value = raw ? source : source.replace(/\r$/, "");
      return {row: renderLogRow(value, {number: i + 1, end}, raw), text: source};
    });
    el(raw ? "log-raw-output" : "log-body").replaceChildren(...logRows.map(({row}) => row));
  }
  el("find-log").disabled = unnumbered;
  if (unnumbered) el("find-log").value = "";
  viewport.scrollTop = viewport.scrollHeight;
  findLogLines();
  return unnumbered;
}

function clearLog() {
  logRequest?.abort();
  logRequest = undefined;
  logRows = [];
  logMatches = [];
  activeLogMatch = -1;
  logText = "";
  el("log-body").replaceChildren();
  el("log-raw-output").replaceChildren();
  el("lines").hidden = true;
  el("raw-log").disabled = false;
  el("find-log").value = "";
  el("find-log").disabled = true;
  el("log-back").disabled = el("log-next").disabled = el("clear-log").disabled = true;
  el("log-matches").textContent = "";
  el("log-empty").hidden = false;
  logStatus = {key: "idle"};
  renderLogStatus();
  const load = el("load");
  if (load) load.disabled = !current || !el("container").value;
}

function setLogExpansion(expanded) {
  logExpanded = expanded;
  el("side").classList.toggle("logs-expanded", expanded);
  const button = el("expand-log");
  button.setAttribute("aria-pressed", String(expanded));
  button.lastElementChild.textContent = diagnostic(expanded ? "restore" : "expand");
}

el("find-log").oninput = findLogLines;
el("find-log").onkeydown = event => {
  if (event.key !== "Enter" || !logMatches.length) return;
  event.preventDefault();
  (event.shiftKey ? el("log-back") : el("log-next")).click();
};
el("log-back").onclick = () => moveLogMatch((activeLogMatch + logMatches.length - 1) % logMatches.length);
el("log-next").onclick = () => moveLogMatch((activeLogMatch + 1) % logMatches.length);
el("raw-log").onchange = () => { if (logText) showLogText(logText); };
el("wrap-log").onchange = () => el("lines").classList.toggle("wrap-log", el("wrap-log").checked);
el("expand-log").onclick = () => setLogExpansion(!logExpanded);
el("previous").onchange = clearLog;
el("container").onchange = () => { el("previous").checked = false; clearLog(); };
el("clear-log").onclick = () => { clearLog(); el("load")?.focus(); };
async function loadPodLogs(stopSignal) {
  const maxLogBytes = 64 * 1024;
  const load = el("load");
  if (!load || !logAccess) return;
  clearLog();
  const pod = current;
  const container = el("container").value;
  if (!pod || !container || !containers(pod).some(c => c.name === container)) return;
  const active = new AbortController();
  logRequest = active;
  const signal = stopSignal ? AbortSignal.any([active.signal, stopSignal]) : active.signal;
  const previous = el("previous").checked;
  const params = new URLSearchParams({ uid: pod.uid, container, previous: String(previous) });
  const url = podPath(pod.namespace) + "/" + segment(pod.name) + "/logs?" + params;
  load.disabled = true;
  el("clear-log").disabled = false;
  logStatus = {key: "loading"};
  renderLogStatus();
  try {
    const response = await request(url, signal);
    if (!/^text\/plain(?:;|$)/i.test(response.headers.get("Content-Type") || "")) throw new Error("Expected plain text");
    if (Number(response.headers.get("Content-Length")) > maxLogBytes || !response.body) throw new Error("Invalid response");
    const reader = response.body.getReader();
    const bytes = new Uint8Array(maxLogBytes);
    let size = 0;
    for (;;) {
      const chunk = await reader.read();
      if (chunk.done) break;
      if (size + chunk.value.length > bytes.length) {
        await reader.cancel();
        throw new Error("Oversize response");
      }
      bytes.set(chunk.value, size);
      size += chunk.value.length;
    }
    if (signal.aborted || current !== pod) return;
    const unnumbered = showLogText(new TextDecoder().decode(bytes.subarray(0, size)));
    logStatus = {
      key: !size ? "empty" : previous ? "previous" : "current",
      time: size ? Date.now() : undefined,
      truncated: response.headers.get("X-Clusterium-Truncated") === "true",
      unnumbered,
    };
    renderLogStatus();
    el("clear-log").disabled = !size;
  } catch (error) {
    if (!signal.aborted && (error.status === 401 || error.status === 403)) loseViewer();
    else if (!signal.aborted) {
      const key = {404: "notFound", 409: "stale", 429: "rateLimited"}[error.status]
        || (error.name === "TimeoutError" ? "timeout" : "error");
      logStatus = {key};
      renderLogStatus();
      el("clear-log").disabled = true;
    }
  } finally {
    if (logRequest === active) {
      if (stopSignal?.aborted) clearLog();
      else { logRequest = undefined; load.disabled = false; }
    }
  }
};
function installLogControls(granted) {
  logAccess = Array.isArray(granted) && granted.includes("load") ? granted : undefined;
  const button = (capability, slot, id, label, fn) => {
    const root = el(slot);
    root.replaceChildren();
    if (!logAccess?.includes(capability)) return null;
    const control = node("button", diagnostic(label));
    control.type = "button";
    control.id = id;
    control.onclick = fn;
    root.append(control);
    return control;
  };
  const dock = button("dock", "log-dock-slot", "toggle-side", "logs", () => setInspector(el("side").hidden));
  if (dock) {
    dock.className = "dock-tab";
    dock.setAttribute("aria-controls", "side");
    dock.setAttribute("aria-label", diagnostic(el("side").hidden ? "show" : "hide"));
    dock.setAttribute("aria-expanded", String(!el("side").hidden));
  }
  const tab = button("inspector", "log-tab-slot", "show-logs", "logs", () => showLogs(true));
  if (tab) {
    tab.disabled = !current || !containers(current).length;
    tab.setAttribute("aria-controls", "logs");
    tab.setAttribute("aria-pressed", String(!el("logs").hidden));
  }
  const load = button("load", "log-load-slot", "load", "load", () => loadPodLogs());
  if (load) {
    load.className = "primary";
    load.disabled = Boolean(logRequest) || !current || !el("container").value;
  }
}
function setInspector(open) {
  open = open && viewer;
  if (open && smallViewport()) setDock("closed", false);
  if (!open) {
    setLogExpansion(false);
    clearLog();
  }
  el("side").hidden = !open;
  document.querySelector("main").classList.toggle("collapsed", !open);
  el("toggle-side")?.setAttribute("aria-label", diagnostic(open ? "hide" : "show"));
  el("toggle-side")?.setAttribute("aria-expanded", String(open));
}
el("close-side").onclick = () => { setInspector(false); (el("toggle-side") || el("toggle")).focus(); };
el("side").onkeydown = event => {
  if (event.key !== "Escape" || event.defaultPrevented) return;
  if (logExpanded) {
    setLogExpansion(false);
    el("expand-log").focus();
  } else el("close-side").click();
};
const mobileViewport = window.matchMedia("(max-width:720px)");
const smallViewport = () => mobileViewport.matches;

function showLogs(logs) {
  logs = logs && Boolean(logAccess);
  if (logs !== !el("logs").hidden) clearLog();
  if (!logs) setLogExpansion(false);
  el("info").hidden = logs;
  el("logs").hidden = !logs;
  el("show-info").setAttribute("aria-pressed", String(!logs));
  el("show-logs")?.setAttribute("aria-pressed", String(logs));
}
el("show-info").onclick = () => showLogs(false);

function choose(pod, manual = true) {
  current = pod;
  el("blank").hidden = Boolean(pod);
  el("selected").hidden = !pod;
  el("previous").checked = false;
  clearLog();
  for (const id of ["pod-summary", "details", "containers", "container", "scope", "name"]) el(id).replaceChildren();
  showLogs(false);
  if (el("show-logs")) el("show-logs").disabled = !pod || !containers(pod).length;
  if (!pod) return;
  el("name").textContent = pod.name;
  el("scope").textContent = pod.namespace + " / Pod";
  renderPodOverview(pod);
  for (const c of containers(pod)) el("container").add(new Option(c.name, c.name));
  if (el("load")) el("load").disabled = !el("container").value;
  if (manual) setInspector(true);
}

function renderPodOverview(pod) {
  for (const id of ["pod-summary", "details", "containers"]) el(id).replaceChildren();
  const containerReadiness = readyCount(pod);
  const restartCount = restarts(pod);
  const statusTone = pod.pod_failure || pod.phase === "Failed" ? "error"
    : pod.ready === true ? "ready" : pod.phase === "Pending" ? "pending" : "";
  const summary = [
    [diagnostic("status"), pod.pod_failure || pod.phase || diagnostic("unknown"), statusTone],
    [diagnostic("ready"), diagnostic(pod.ready === true ? "yes" : pod.ready === false ? "no" : "unknown") + (containerReadiness === "—" ? "" : " · " + containerReadiness), pod.ready === true ? "ready" : ""],
    [diagnostic("restarts"), restartCount, restartCount > 0 ? "pending" : ""],
  ];
  for (const [key, value, tone] of summary) {
    const label = document.createElement("div");
    const metric = node("dd", value);
    if (tone) metric.dataset.tone = tone;
    label.append(node("dt", key), metric);
    el("pod-summary").append(label);
  }
  const details = [
    [diagnostic("node"), pod.node_name || diagnostic("unscheduled")], [diagnostic("ip"), pod.ips?.join(", ")],
    [diagnostic("created"), pod.created], [diagnostic("uid"), pod.uid],
  ];
  for (const [key, value] of details) {
    if (value !== undefined && value !== "") el("details").append(node("dt", key), node("dd", value));
  }
  for (const c of containers(pod)) {
    const article = document.createElement("article");
    const title = document.createElement("div");
    title.className = "container-title";
    title.append(node("strong", c.name));
    if (logAccess) {
      const logs = node("button", diagnostic("logs"));
      logs.type = "button";
      logs.setAttribute("aria-label", diagnostic("logs") + ": " + c.name);
      logs.onclick = () => {
        el("container").value = c.name;
        el("previous").checked = false;
        clearLog();
        showLogs(true);
        el("load")?.focus();
      };
      title.append(logs);
    }
    const state = [c.state, c.ready == null ? "" : diagnostic(c.ready ? "ready" : "notReady")].filter(Boolean);
    state.push(diagnostic("restarts") + ": " + (c.restarts ?? "—"));
    article.append(title, node("small", state.join(" · ")));
    if (c.image) {
      const image = node("small", c.image);
      image.className = "container-image";
      article.append(image);
    }
    el("containers").append(article);
  }
  if (!containers(pod).length) el("containers").textContent = diagnostic("noContainers");
}

function renderNamespaceOptions() {
  const names = Array.from(new Set([...publicNamespaces, ...viewerNamespaces, scope()].filter(Boolean))).sort();
  el("namespace").replaceChildren(new Option(tr("All namespaces"), ""), ...names.map(ns => new Option(ns, ns)));
  el("namespace").value = scope();
}
function setMapNamespace(namespace, podsOnly = false) {
  if (scope() === namespace && !podsOnly) return;
  mapNamespace = namespace;
  renderNamespaceOptions();
  syncMapNamespace(podsOnly);
  syncPrompt();
}
function syncMapNamespace(podsOnly = false) {
  el("map").contentWindow?.postMessage({ type: "clusterium:namespace", namespace: scope(), resourceKind: podsOnly ? "pod" : undefined }, location.origin);
}
window.addEventListener("message", event => {
  if (event.origin !== location.origin || event.source !== el("map").contentWindow) return;
  if (event.data?.type === "clusterium:map-ready") {
    syncMapNamespace();
    syncMapPreferences();
    syncMapDock(true);
    // A deep link can open Settings before the embedded map is listening.
    if (!el("settings").hidden && !settingReady) requestMapSetting("read");
  }
  if (event.data?.type === "clusterium:map-settings-result") { receiveMapSetting(event.data); return; }
  if (event.data?.type === "clusterium:map-namespaces" && Array.isArray(event.data.namespaces)) {
    const names = event.data.namespaces.slice(0, 512).filter(ns => typeof ns === "string" && namespaceName.test(ns));
    if (names.join("/") !== publicNamespaces.join("/")) {
      publicNamespaces = names;
      renderNamespaceOptions();
      if (!el("settings").hidden && !settingDraftDirty && !settingRequest) requestMapSetting("read");
    }
  }
  if (event.data?.type === "clusterium:choose-namespace" &&
      typeof event.data.namespace === "string" && (event.data.namespace === "" || namespaceName.test(event.data.namespace))) {
    setMapNamespace(event.data.namespace);
    if (viewer) refresh();
    return;
  }
  if (event.data?.type === "clusterium:public-pods-result" && pendingPublic && pendingPublic.id === event.data.id) {
    pendingPublic.finish(event.data);
    return;
  }
  if (!privateView || event.data?.type !== "clusterium:pod-selected") return;
  const pod = items.find(item => item.uid === event.data.uid && item.namespace === event.data.namespace
    && (!scope() || scope() === item.namespace));
  if (!pod || !viewer) return;
  const sameOpenLog = current?.uid === pod.uid && !el("side").hidden && !el("logs").hidden;
  if (sameOpenLog) return;
  choose(pod);
  if (!logAccess || !el("container").value) return;
  showLogs(true);
  void loadPodLogs();
});
function resetInventory() {
  items = [];
  truncated = false;
  choose(undefined);
  el("stamp").textContent = "";
}
function busy(isBusy) {
  el("refresh").disabled = isBusy;
}
function loseViewer() {
  inventoryRequest?.abort();
  inventoryRequest = undefined;
  clearTimeout(viewerTimer);
  if (viewer) clearTerminal();
  scopedPermissions = undefined;
  viewer = false;
  admin = false;
  syncCaptureControl();
  setInspector(false);
  installLogControls(undefined);
  resetInventory();
  syncPrompt();
  el("viewer-tools").hidden = true;
  el("account").open = false;
  el("viewer-logout").hidden = true;
  viewerNamespaces = [];
  keyManagement = false;
  syncKeyPanel();
  accountSession = undefined;
  clearAccountSettings();
  renderAccessAvailability();
  updateAccountMenu();
  renderNamespaceOptions();
  canUnlock = false;
  updateMode();
  busy(false);
  setNotice("");
}
async function refresh(session = false, inventory = true, stopSignal) {
  inventoryRequest?.abort();
  const active = new AbortController();
  inventoryRequest = active;
  const signal = stopSignal ? AbortSignal.any([active.signal, stopSignal]) : active.signal;
  const selected = current?.uid;
  busy(true);
  resetInventory();
  setNotice(tr("Loading…"));
  try {
    if (session || !viewer) {
      const identity = await (await request("/session", signal)).json();
      if (signal.aborted) return;
      if (!identity.login || !Array.isArray(identity.namespaces) || identity.namespaces.length === 0) throw new Error("No namespace");
      viewer = true;
      admin = identity.admin === true && identity.login === "admin";
      const passwordSession = (admin || identity.login === "scoped") &&
        identity.accountManagement === true && /^[a-f0-9]{64}$/.test(identity.accountId);
      const manage = admin && identity.userManagement === true;
      accountSession = {
        passwordSession,
        name: passwordSession ? identity.username : "",
        manage,
        deviceOwner: manage && identity.accountId === undefined,
        ownTokens: passwordSession && !admin,
      };
      scopedPermissions = identity.login === "scoped" ? new Set(Array.isArray(identity.permissions) ? identity.permissions : []) : undefined;
      installLogControls(!scopedPermissions || scopedPermissions.has("logs") ? identity.logControls : undefined);
      clearTimeout(viewerTimer);
      syncCaptureControl();
      const remaining = Date.parse(identity.viewExpiresAt) - Date.now();
      if (Number.isFinite(remaining)) viewerTimer = setTimeout(loseViewer, Math.max(0, remaining));
      el("identity").textContent = identity.username || identity.login;
      updateAccountMenu();
      el("viewer-tools").hidden = false;
      el("viewer-logout").hidden = false;
      el("blank").querySelector("p").textContent = diagnostic(logAccess ? "pickLogs" : "pick");
      canUnlock = !scopedPermissions && identity.controlAvailable === true;
      updateMode(identity.controlExpiresAt);
      viewerNamespaces = Array.from(new Set(identity.namespaces.slice(0, 12).filter(ns => typeof ns === "string" && namespaceName.test(ns))));
      keyManagement = admin && identity.keyManagement === true;
      syncKeyPanel();
      renderAccountSettings();
      renderAccessAvailability();
      renderNamespaceOptions();
    }
    syncMapNamespace();
    const ns = scope();
    const namespaces = ns ? viewerNamespaces.filter(candidate => candidate === ns) : viewerNamespaces;
    const next = [];
    let partial = false;
    const readSignal = AbortSignal.any([signal, AbortSignal.timeout(12000)]);
    if (inventory) for (const name of namespaces) {
      const data = await (await request(podPath(name), readSignal)).json();
      if (!Array.isArray(data.items) || data.items.some(p => !p.uid || !p.name || (p.namespace && p.namespace !== name))) throw new Error("Unexpected inventory");
      next.push(...data.items.map(p => ({ ...p, namespace: name })));
      partial ||= Boolean(data.truncated);
    }
    if (signal.aborted || scope() !== ns) return;
    items = next;
    truncated = partial;
    if (selected) choose(items.find(p => p.uid === selected), false);
    syncPrompt();
    setNotice(!inventory || !namespaces.length || items.length ? "" : tr("No Pods in this namespace."));
    el("stamp").textContent = tr("Updated ") + fmtTime(Date.now());
    return true;
  } catch (error) {
    if (signal.aborted) return;
    if (error.status === 401 || error.status === 403) {
      loseViewer();
      return false;
    }
    if (!el("namespace").value) {
      el("identity").textContent = tr("Access not verified");
      canUnlock = false;
      updateMode();
    }
    setNotice(errorMessage(error), true);
    return false;
  } finally {
    // A canceled terminal read must not alter a newer refresh.
    if (inventoryRequest === active) {
      inventoryRequest = undefined;
      busy(false);
      if (stopSignal?.aborted) setNotice("");
    }
  }
}
el("refresh").onclick = () => { el("account").open = false; refresh(); };
document.addEventListener("pointerdown", event => {
  if (!el("account").contains(event.target)) el("account").open = false;
});
el("account").onkeydown = event => {
  if (event.key === "Escape") {
    el("account").open = false;
    el("account").querySelector("summary").focus();
  }
};
el("namespace").onchange = () => {
  setMapNamespace(el("namespace").value);
  if (viewer) refresh();
};

const readCommand = /^(get|describe) +(pods?|po)(?: +([a-z0-9][a-z0-9.-]{0,252}))?$/;
function parseNamespaceFlags(input) {
  const tokens = input.split(/\s+/);
  const command = [];
  let namespace, all = false;
  for (let i = 0; i < tokens.length; i++) {
    const token = tokens[i];
    if (token === "-A" || token === "--all-namespaces") { all = true; continue; }
    if (token === "-n" || token === "--namespace" || /^(?:-n|--namespace)=/.test(token)) {
      const value = token.includes("=") ? token.slice(token.indexOf("=") + 1) : tokens[++i];
      if (!value || !namespaceName.test(value) || namespace !== undefined) return null;
      namespace = value;
      continue;
    }
    command.push(token);
  }
  return { input: command.join(" "), target: namespace ?? (all ? "" : undefined) };
}
const logCommand = /^logs +([a-z0-9][a-z0-9.-]{0,252})(?: +-c +([a-z0-9][a-z0-9-]{0,62}))?(?: +(--previous|-p))?$/;
const commandHistory = [];
let historyIndex = 0, historyDraft = "", activeCommand;
let dockMode = "closed", lastDockMode = "compact";
const dockOpen = () => dockMode !== "closed";

function terminalIdentity() {
  if (accountSession?.name) return accountSession.name;
  if (scopedPermissions) return "scoped";

  return admin ? "admin" : viewer ? "viewer" : "guest";
}

function drawPrompt(target) {
  const user = node("span", terminalIdentity() + "@clusterium");
  user.className = "terminal-user";
  const colon = node("span", ":");
  colon.className = "terminal-colon";
  const dir = node("span", "~");
  dir.className = "terminal-dir";
  target.replaceChildren(user, colon, dir, node("span", "$"));
}
function syncPrompt() {
  drawPrompt(el("prompt"));
  el("terminal-scope").textContent = scope() || tr("All namespaces");
  const role = el("terminal-role");
  role.textContent = tr(admin ? "Admin" : "Read-only");
  role.dataset.admin = String(admin);
  el("dock").setAttribute("aria-label", tr(admin ? "Terminal with admin access" : "Read-only terminal"));
  if (el("terminal-command-guide").open) el("terminal-command-list").textContent = terminalHelpText();
  syncCompletion();
}
function syncComposer() {
  syncCompletion();
  el("query-form").setAttribute("aria-busy", String(Boolean(activeCommand)));
  const expanded = dockMode === "expanded";
  el("terminal-expand").setAttribute("aria-pressed", String(expanded));
  el("terminal-expand").lastElementChild.textContent = tr(expanded ? "Restore" : "Expand");
}
function appendTerminal(command, content) {
  const output = el("output");
  const entry = document.createElement("div");
  entry.className = "terminal-entry";
  if (command) {
    const commandLine = node("div", "");
    commandLine.className = "terminal-command-line";
    const prefix = node("span", "");
    drawPrompt(prefix);
    prefix.className = "terminal-prompt";
    commandLine.append(prefix, document.createTextNode(" " + command));
    entry.append(commandLine);
  }
  entry.append(content);
  output.append(entry);
  while (output.childElementCount > 20) output.firstElementChild.remove();
  scrollToPrompt();
}
function printTerminal(text, command) {
  appendTerminal(command, node("pre", text || ""));
}
function printPodTable(summary, headings, rows, command) {
  const item = node("div", "");
  const caption = node("div", summary);
  caption.className = "terminal-summary";
  const table = node("table", "");
  const head = table.createTHead().insertRow();
  headings.forEach(label => {
    const th = node("th", label);
    th.scope = "col";
    head.append(th);
  });
  const body = table.createTBody();
  for (const values of rows) {
    const row = body.insertRow();
    for (const value of values) row.append(node("td", value));
  }
  item.append(caption, table);
  appendTerminal(command, item);
}
function scrollToPrompt() {
  const dock = el("dock");
  dock.scrollTop = dock.scrollHeight;
}
function interruptCommand() {
  const command = activeCommand;
  activeCommand = undefined;
  command?.controller.abort();
}
function clearTerminal() {
  interruptCommand();
  cmdInput.value = "";
  el("output").replaceChildren();
  commandHistory.length = 0;
  historyIndex = 0;
  historyDraft = "";
  syncComposer();
}
let publishedDockMode, publishedDockInset;
function syncMapDock(force = false) {
  // Read the unanimated target in outer viewport pixels, not iframe dvh or
  // the tray's interpolated height. Only target changes cross the frame.
  const inset = el("terminal-inset").offsetHeight;
  if (!force && dockMode === publishedDockMode && inset === publishedDockInset) return;
  publishedDockMode = dockMode;
  publishedDockInset = inset;
  el("map").contentWindow?.postMessage({type: "clusterium:terminal-dock", mode: dockMode, inset}, location.origin);
}
// One target state drives both the accessible controls and the CSS transition.
function setDock(mode, focusToggle = true) {
  if (mode === dockMode) return;
  const wasOpen = dockOpen();
  dockMode = mode;
  const open = dockOpen();
  const dock = el("dock");
  const tools = el("terminal-tools");
  const toggle = el("toggle");

  if (open) {
    lastDockMode = mode;
    if (!wasOpen && smallViewport()) setInspector(false);
  } else {
    if (focusToggle || dock.contains(document.activeElement) || tools.contains(document.activeElement)) {
      toggle.focus({preventScroll: true});
    }
  }

  el("terminal-dock").dataset.mode = mode;
  syncMapDock();
  dock.inert = !open;
  dock.setAttribute("aria-hidden", String(!open));
  el("terminal-scope").hidden = !open;
  tools.hidden = !open;
  toggle.setAttribute("aria-expanded", String(open));
  syncComposer();
  if (open && !wasOpen) {
    syncPrompt();
    el("query").focus({preventScroll: true});
    scrollToPrompt();
  }
}
el("toggle").onclick = () => setDock(dockOpen() ? "closed" : lastDockMode);
el("close-terminal").onclick = () => setDock("closed");
el("open-command-guide").onclick = () => {
  el("terminal-command-list").textContent = terminalHelpText();
  el("terminal-command-guide").showModal();
};
el("close-command-guide").onclick = () => el("terminal-command-guide").close();
el("terminal-expand").onclick = () => setDock(dockMode === "expanded" ? "compact" : "expanded");
el("terminal-tray").addEventListener("transitionend", event => {
  if (event.target === el("terminal-tray") && event.propertyName === "height" && dockOpen() &&
      document.activeElement === cmdInput) {
    scrollToPrompt();
  }
});
if (window.ResizeObserver) {
  new window.ResizeObserver(() => syncMapDock()).observe(el("terminal-inset"));
} else {
  window.addEventListener("resize", () => syncMapDock());
}
mobileViewport.addEventListener("change", () => {
  if (!smallViewport() || !dockOpen() || el("side").hidden) return;
  if (el("side").contains(document.activeElement)) setDock("closed", false);
  else setInspector(false);
});
const cmdInput = el("query");
function rememberCommand(command) {
  if (commandHistory.at(-1) !== command) {
    commandHistory.push(command);
    if (commandHistory.length > 32) commandHistory.shift();
  }
  historyIndex = commandHistory.length;
  historyDraft = "";
}
// Complete only supported commands, using data already authorized and displayed.
// Never ask the cluster for suggestions or treat typed input as shell syntax.
function kubectlCompletion(value) {
  if (!/^kubectl(?: |$)/.test(value) || value.length >= 384) return "";
  const choices = ["kubectl get pods", "kubectl describe pod "];
  if (logAccess && viewer) choices.push("kubectl logs ");
  for (const resource of extraReads) if (mayRead(resource)) choices.push("kubectl get " + resource);
  // A complete command is a stopping point. Offer flags after a space.
  if (value.startsWith("kubectl get pods ")) choices.push("kubectl get pods -A", "kubectl get pods -n ");
  let result = choices.find(choice => choice.startsWith(value) && choice !== value);
  if (result) return result;
  const ns = /^(kubectl (?:get pods|describe pod [a-z0-9.-]+|logs [a-z0-9.-]+) (?:-n |--namespace[ =]))([a-z0-9-]*)$/.exec(value);
  if (ns && (!value.startsWith("kubectl logs ") || (viewer && logAccess))) {
    const list = viewer ? viewerNamespaces : publicNamespaces;
    const match = list.find(name => name.startsWith(ns[2]));
    if (match) result = ns[1] + match;
  }
  const pod = /^(kubectl (?:describe pod|logs) )([a-z0-9.-]*)$/.exec(value);
  if (pod && viewer && (logAccess || !value.startsWith("kubectl logs "))) {
    const eligible = item => (!scope() || scope() === item.namespace) && item.name.startsWith(pod[2]);
    const match = current && eligible(current) ? current : items.find(eligible);
    if (match) result = pod[1] + match.name;
  }
  return result && result !== value && result.length <= 384 ? result : "";
}
let composing = false;
function activeCompletion() {
  if (composing || activeCommand || document.activeElement !== cmdInput ||
      cmdInput.selectionStart !== cmdInput.value.length || cmdInput.selectionEnd !== cmdInput.value.length) return "";
  return kubectlCompletion(cmdInput.value);
}
function syncCompletion() {
  const match = activeCompletion();
  el("query-prefix").textContent = match ? cmdInput.value : "";
  el("query-ghost").textContent = match.slice(cmdInput.value.length);
  el("query-mirror").scrollLeft = cmdInput.scrollLeft;
  const status = el("query-completion");
  const label = match ? tr("Tab to complete: ") + match : "";
  if (status.textContent !== label) status.textContent = label;
}
// Never keep a key supplied as a shell argument in the editor or its history.
const inlineAdminLogin = /^\s*clusterium\s+login\s+/i;
function redirectInlineLogin(value) {
  if (!inlineAdminLogin.test(value)) return false;
  cmdInput.value = "";
  if (!activeCommand) openKeySignIn();
  syncCompletion();
  return true;
}
function commandWithInsertion(data) {
  return cmdInput.value.slice(0, cmdInput.selectionStart) + data + cmdInput.value.slice(cmdInput.selectionEnd);
}
cmdInput.onpaste = event => {
  const text = event.clipboardData?.getData("text");
  if (text && redirectInlineLogin(commandWithInsertion(text))) event.preventDefault();
};
cmdInput.onbeforeinput = event => {
  if (event.cancelable && event.inputType.startsWith("insert") && event.data &&
      redirectInlineLogin(commandWithInsertion(event.data))) event.preventDefault();
};
cmdInput.oninput = () => {
  if (redirectInlineLogin(cmdInput.value)) return;
  historyIndex = commandHistory.length;
  syncCompletion();
  scrollToPrompt();
};
cmdInput.oncompositionstart = () => { composing = true; syncCompletion(); };
cmdInput.oncompositionend = () => { composing = false; syncCompletion(); };
cmdInput.onfocus = cmdInput.onblur = cmdInput.onclick = cmdInput.onkeyup = syncCompletion;
cmdInput.onscroll = () => { el("query-mirror").scrollLeft = cmdInput.scrollLeft; };
document.addEventListener("selectionchange", () => {
  if (document.activeElement === cmdInput) syncCompletion();
});
el("dock").onclick = event => {
  if (!dockOpen() || event.button !== 0 || event.detail > 1 ||
      event.ctrlKey || event.metaKey || event.altKey || event.shiftKey ||
      event.target.closest?.("a, button, input, select, textarea, label, [contenteditable], [role='button']") ||
      window.getSelection()?.toString()) return;
  cmdInput.focus({preventScroll: true});
  // Don't move old output away from the pointer between native double-clicks.
  if (!el("output").contains(event.target)) scrollToPrompt();
};
el("dock").onkeydown = event => {
  if (event.isComposing || composing) return;
  if (event.target === cmdInput && event.key === "Tab" && !event.shiftKey && !event.altKey && !event.ctrlKey && !event.metaKey) {
    const match = activeCompletion();
    if (!match) return;
    event.preventDefault();
    cmdInput.value = match;
    cmdInput.setSelectionRange(match.length, match.length);
    historyIndex = commandHistory.length;
    syncCompletion();
    scrollToPrompt();
    return;
  }
  if (event.key === "Escape") { event.preventDefault(); setDock("closed"); return; }
  if (event.target !== cmdInput) return;
  if (event.ctrlKey && !event.altKey && !event.metaKey && !event.shiftKey) {
    if (terminalControlKey(event.key.toLowerCase())) event.preventDefault();
    return;
  }
  if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return;
  if (event.key === "ArrowUp" || event.key === "ArrowDown") {
    if (!commandHistory.length || (event.key === "ArrowDown" && historyIndex === commandHistory.length)) return;
    event.preventDefault();
    if (historyIndex === commandHistory.length && event.key === "ArrowUp") historyDraft = cmdInput.value;
    historyIndex = Math.max(0, Math.min(commandHistory.length, historyIndex + (event.key === "ArrowUp" ? -1 : 1)));
    cmdInput.value = historyIndex === commandHistory.length ? historyDraft : commandHistory[historyIndex];
    cmdInput.setSelectionRange(cmdInput.value.length, cmdInput.value.length);
    syncComposer();
  }
};
function terminalControlKey(key) {
  const start = cmdInput.selectionStart;
  const end = cmdInput.selectionEnd;
  switch (key) {
    case "c": {
      // Leave Ctrl+C to the browser if input or page text is selected.
      if (start !== end || window.getSelection()?.toString()) return false;
      if (activeCommand?.committing) {
        printTerminal("A confirmed change has already been sent. Wait for its result.");
        return true;
      }
      interruptCommand();
      cmdInput.value = "";
      historyIndex = commandHistory.length;
      historyDraft = "";
      printTerminal("^C");
      syncComposer();
      return true;
    }
    case "l":
      el("output").replaceChildren();
      return true;
    case "a":
      cmdInput.setSelectionRange(0, 0);
      break;
    case "e":
      cmdInput.setSelectionRange(cmdInput.value.length, cmdInput.value.length);
      break;
    case "u":
      cmdInput.value = cmdInput.value.slice(start);
      cmdInput.setSelectionRange(0, end - start);
      historyIndex = commandHistory.length;
      break;
    default:
      return false;
  }
  syncCompletion();
  return true;
}
let publicReq = 0, pendingPublic;
function publicInventory(name, signal) {
  const id = ++publicReq;
  return new Promise(resolve => {
    const abort = () => finish(null);
    const finish = value => {
      clearTimeout(timer);
      signal.removeEventListener("abort", abort);
      if (pendingPublic?.id === id) pendingPublic = undefined;
      resolve(value);
    };
    const timer = setTimeout(() => finish(null), 2200);
    pendingPublic = {id, finish};
    signal.addEventListener("abort", abort, {once: true});
    el("map").contentWindow?.postMessage({
      type: "clusterium:public-pods", id, namespace: scope(), name: name || "",
    }, location.origin);
  });
}
async function queryPublic(match, logs, command, signal) {
  if (logs) {
    printTerminal(tr("Pod logs are not available in the shared view."), command);
    return;
  }
  const data = await publicInventory(match[3], signal);
  if (signal.aborted) return;
  if (!data || !data.ready || !Array.isArray(data.items)) {
    printTerminal(tr("Waiting for the public inventory. Try again shortly."), command);
    return;
  }
  const items = data.items.slice(0, 200);
  if (!items.length) { printTerminal(tr("No matching Pods."), command); return; }
  if (match[1] === "describe") {
    if (items.length > 1) { printTerminal(tr("Pod name is ambiguous. Add -n NAMESPACE."), command); return; }
    const p = items[0];
    printTerminal([p.namespace + "/" + p.name, tr("Status") + ": " + p.status, "Node: " + (p.node || "—")].join("\n"), command);
    return;
  }
  printPodTable(tr("Public inventory") + " · " + items.length + (data.truncated ? " (partial)" : ""),
    ["NAMESPACE", "NAME", "STATUS", "NODE"],
    items.map(p => [p.namespace, p.name, p.status, p.node || "—"]), command);
}
function terminalHelpText() {
  const commands = [
    tr("Kubernetes commands"),
    "  kubectl get pods [-A | -n NAMESPACE]",
    "  kubectl describe pod NAME [-n NAMESPACE]",
  ];
  if (viewer && logAccess) commands.push("  kubectl logs NAME [-n NAMESPACE] [-c CONTAINER] [--previous]");
  if (scopedPermissions) {
    for (const resource of extraReads) if (mayRead(resource)) commands.push("  kubectl get " + resource + " -n NAMESPACE");
  }
  if (!urlParams.has("share")) {
    commands.push("", tr("Clusterium commands"));
    if (scopedPermissions) commands.push("  clusterium logout");
    else if (admin) commands.push("  clusterium logout · clusterium update-key",
      tr("update-key shows how to rotate the key on the trusted console host."));
    else commands.push("  clusterium login", "",
      tr("On the trusted Console node, create the first admin key:"),
      "  sudo /usr/local/sbin/clusterium init-key",
      tr("Use the private file path printed on that node. Paste the key only into the masked login prompt, not into the command."));
  }
  if (admin) commands.push("", tr("Scoped admin commands"),
    "  kubectl get deployments|services|events -n NAMESPACE",
    tr("Namespace and Kubernetes permissions still apply."),
    tr("Optional: the server must allow the target and you must confirm."),
    "  kubectl rollout restart deployment/NAME -n NAMESPACE",
    "  kubectl rollout restart statefulset/NAME -n NAMESPACE",
    tr("StatefulSet restart requires an exact per-object grant."),
    "  kubectl scale deployment NAME --replicas=N -n NAMESPACE (1–10)",
  );
  commands.push("", "  whoami · clear · help", "", tr("Keyboard shortcuts"),
    tr("Tab: Complete · ↑/↓: History · Ctrl+C: Cancel · Ctrl+L: Clear screen"),
    tr("Ctrl+A/E: Start/end of line · Ctrl+U: Delete before cursor"));
  return commands.join("\n");
}
async function query(line, signal) {
  const entered = line.trim();
  if (!entered) return;
  if (/^clusterium(?:\s|$)/i.test(entered)) {
    await clusteriumCommand(entered, signal);
    return;
  }
  if (/\bPOD\b/.test(entered)) {
    printTerminal(tr("Replace POD with a Pod name, or select one on the map."));
    return;
  }
  el("query").value = "";
  const input = entered.replace(/^kubectl +/, "");
  if (input === "clear") { rememberCommand("clear"); el("output").replaceChildren(); return; }
  if (input === "help") {
    rememberCommand("help");
    printTerminal(terminalHelpText(), "help");
    return;
  }
  if (input === "whoami") { rememberCommand("whoami"); printTerminal(terminalIdentity(), "whoami"); return; }
  const scoped = entered.startsWith("kubectl ") && (writeAdminCommand(input) || readAdminCommand(input));
  if (scoped) { await runAdminKubeCommand(scoped, entered, signal); return; }
  if (!scopedPermissions && /^kubectl +rollout +restart(?: |$)/.test(entered)) {
    el("query").value = entered;
    printTerminal("Use kubectl rollout restart deployment/NAME -n NAMESPACE or kubectl rollout restart statefulset/NAME -n NAMESPACE.");
    return;
  }
  const parsed = parseNamespaceFlags(input);
  const logs = parsed && logCommand.exec(parsed.input);
  const match = parsed && readCommand.exec(parsed.input);
  if (!logs && (!match || (match[1] === "describe" && !match[3]))) {
    el("query").value = entered;
    printTerminal(tr("Unsupported command. Type help for available commands."));
    return;
  }
  const command = "kubectl " + input;
  if (parsed.target !== undefined) setMapNamespace(parsed.target, true);
  rememberCommand(command);
  if (!privateView || !viewer || (logs && !logAccess)) {
    await queryPublic(match, logs, command, signal);
    return;
  }
  if (scope() && !viewerNamespaces.includes(scope())) {
    resetInventory();
    printTerminal("Access denied: the map is public, but Viewer cannot query Pods in " + scope() + ".", command);
    return;
  }
  const refreshed = await refresh(false, true, signal);
  if (signal.aborted) return;
  if (!refreshed) {
    printTerminal("Could not refresh private Pods. Reopen Viewer mode if the session expired.", command);
    return;
  }
  if (logs) {
    const matching = items.filter(p => p.name === logs[1]);
    if (matching.length > 1) {
      printTerminal(tr("Pod name is ambiguous. Add -n NAMESPACE."), command);
      return;
    }
    const pod = matching[0];
    if (!pod || (logs[2] && !containers(pod).some(c => c.name === logs[2]))) {
      printTerminal("pod or container not found in this namespace.", command);
      return;
    }
    choose(pod);
    if (logs[2]) el("container").value = logs[2];
    el("previous").checked = Boolean(logs[3]);
    showLogs(true);
    const loading = loadPodLogs(signal);
    printTerminal(tr("Log output is shown in the Pod inspector."), command);
    await loading;
    return;
  }
  const name = match[3];
  const visible = items.filter(p => !name || p.name === name);
  if (!visible.length) {
    printTerminal(truncated ? "No match in this partial list." : tr("No matching Pods."), command);
  } else if (match[1] === "describe") {
    if (visible.length > 1) {
      printTerminal(tr("Pod name is ambiguous. Add -n NAMESPACE."), command);
      return;
    }
    const pod = visible[0];
    choose(pod);
    const description = [
      pod.namespace + "/" + pod.name,
      diagnostic("status") + ": " + (pod.pod_failure || pod.phase || diagnostic("unknown")),
      diagnostic("node") + ": " + (pod.node_name || diagnostic("unscheduled")),
      diagnostic("ready") + ": " + readyCount(pod),
      diagnostic("restarts") + ": " + restarts(pod),
      diagnostic("ip") + ": " + (pod.ips?.join(", ") || "—"),
      diagnostic("created") + ": " + (pod.created || "—"),
      diagnostic("uid") + ": " + pod.uid,
    ];
    if (containers(pod).length) {
      description.push("", diagnostic("containers") + ":");
      for (const container of containers(pod)) {
        const info = [container.name, container.state,
          container.ready == null ? "" : diagnostic(container.ready ? "ready" : "notReady"),
          diagnostic("restarts") + ": " + (container.restarts ?? "—"), container.image].filter(Boolean);
        description.push("  " + info.join(" · "));
      }
    }
    printTerminal(description.join("\n"), command);
  } else {
    const rows = visible.slice(0, 500);
    printPodTable((scope() || "Authorized namespaces") + " · " + rows.length + (truncated || visible.length > rows.length ? " (partial)" : ""),
      [...(scope() ? [] : ["NAMESPACE"]), "NAME", "STATUS", "READY", "RESTARTS", "NODE"],
      rows.map(p => [...(scope() ? [] : [p.namespace]), p.name, statusOf(p), readyCount(p), restarts(p), p.node_name || "—"]), command);
  }
}
let pendingAdminConfirmation;

function openKeySignIn() {
  if (urlParams.has("share")) {
    printTerminal("Admin login is unavailable in the shared view. Open Clusterium directly.");
    return;
  }
  if (scopedPermissions) {
    printTerminal(tr(accountSession?.passwordSession ? "Sign out before using another credential." : "Sign out with clusterium logout before using another key."));
    return;
  }
  if (admin) {
    printTerminal("Already signed in as admin. Use clusterium logout to end the session.");
    return;
  }
  location.assign("/sign-in?method=key");
}
async function clusteriumCommand(input, signal) {
  cmdInput.value = "";
  if (/^clusterium\s+login$/i.test(input)) {
    openKeySignIn();
  } else if (/^clusterium\s+logout$/i.test(input)) {
    if (!admin && !scopedPermissions) { printTerminal("No active admin session."); return; }
    try {
      const response = await consoleFetch(accountSession?.passwordSession ? accountAuthPath : "/ops/auth/key", signal, "DELETE");
      if (response.status !== 204) throw new Error("Unexpected sign-out result");
      if (!signal.aborted) location.replace("/sign-in");
    } catch {
      if (!signal.aborted) printTerminal("Could not sign out. Try again.");
    }
  } else if (scopedPermissions) {
    printTerminal(tr(accountSession?.passwordSession ? "This account does not grant that command." : "This key does not grant that command."));
  } else if (/^clusterium\s+update-key$/i.test(input)) {
    printTerminal(admin
      ? "On the trusted console host, run sudo /usr/local/sbin/clusterium update-key. The browser cannot rotate or display the key."
      : "Rotate the key on the trusted console host using the local operator CLI. The browser cannot rotate or display the key.");
  } else {
    printTerminal("Use clusterium login, clusterium logout, or clusterium update-key without arguments.");
  }
}

const adminResources = new Map([
  ["deploy", "deployments"], ["deployment", "deployments"], ["deployments", "deployments"],
  ["svc", "services"], ["service", "services"], ["services", "services"],
  ["ev", "events"], ["event", "events"], ["events", "events"],
]);
const objectName = "[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?";
const restartCommand = new RegExp("^rollout +restart +deployment(?: +|/)(" + objectName + ") +-n +([^ ]+)$");
const statefulRestartCommand = new RegExp("^rollout +restart +statefulset/(" + objectName + ") +-n +([^ ]+)$");
const workloadKind = target => target.kind ?? "deployment";
const workloadLabel = target => workloadKind(target) === "statefulset" ? "StatefulSet" : "Deployment";
const scaleCommand = new RegExp("^scale +deployment(?: +|/)(" + objectName + ") +--replicas=(10|[1-9]) +-n +([^ ]+)$");
function readAdminCommand(input) {
  const parsed = parseNamespaceFlags(input);
  const [verb, kind, resource] = parsed?.input.split(" ") || [];
  if (verb !== "get" || resource || !adminResources.has(kind)) return;
  return {resource: adminResources.get(kind), namespace: parsed.target ?? scope()};
}
function writeAdminCommand(input) {
  const restart = restartCommand.exec(input);
  if (restart) return {action: "restart", name: restart[1], namespace: restart[2]};
  const statefulRestart = statefulRestartCommand.exec(input);
  if (statefulRestart) return {kind: "statefulset", action: "restart", name: statefulRestart[1], namespace: statefulRestart[2]};
  const scale = scaleCommand.exec(input);
  if (scale) return {action: "scale", name: scale[1], namespace: scale[3], replicas: Number(scale[2])};
}
function readRows(resource, objects, namespace) {
  const rows = objects.slice(0, 200).filter(item => item && item.namespace === namespace);
  const text = value => typeof value === "string" ? value.slice(0, 253) : "—";
  const number = value => Number.isSafeInteger(value) && value >= 0 ? String(value) : "—";
  if (resource === "deployments") return [
    ["NAME", "READY", "AVAILABLE", "DESIRED"],
    rows.map(item => [text(item.name), number(item.readyReplicas), number(item.availableReplicas), number(item.replicas)]),
  ];
  if (resource === "services") return [
    ["NAME", "TYPE", "PORTS"],
    rows.map(item => [
      text(item.name), text(item.type), Array.isArray(item.ports) ?
        item.ports.slice(0, 16).filter(port => port && typeof port === "object").map(port => number(port.port) + "/" + text(port.protocol)).join(", ") : "—",
    ]),
  ];
  return [
    ["TYPE", "REASON", "OBJECT", "COUNT", "LAST SEEN"],
    rows.map(item => [text(item.type), text(item.reason), text(item.kind) + "/" + text(item.object), number(item.count), text(item.lastSeen)]),
  ];
}
async function runAdminKubeCommand(scoped, command, signal) {
  if (scoped.action ? !admin : !mayRead(scoped.resource)) {
    printTerminal(scopedPermissions ? tr(accountSession?.passwordSession ? "This account does not grant that command." : "This key does not grant that command.") : "Admin access required. Type clusterium login.");
    return;
  }
  const {namespace, resource} = scoped;
  if (!namespaceName.test(namespace || "") || !viewerNamespaces.includes(namespace)) {
    printTerminal("Use -n with an authorized namespace.");
    return;
  }
  rememberCommand(command);
  try {
    if (scoped.action) await requestAdminChange(scoped, command, signal);
    else {
      const response = await request("/namespaces/" + segment(namespace) + "/" + resource, signal);
      const inventory = await response.json();
      if (signal.aborted) return;
      if (!Array.isArray(inventory.items)) throw new Error("Invalid resource inventory");
      const [headers, rows] = readRows(resource, inventory.items, namespace);
      if (!rows.length) printTerminal("No matching resources.", command);
      else printPodTable(namespace + " · " + rows.length + (inventory.truncated || inventory.items.length > 200 ? " (partial)" : ""), headers, rows, command);
    }
  } catch (error) {
    if (signal.aborted) return;
    switch (error.status) {
      case 401:
        loseViewer();
        printTerminal("Admin session expired. Type clusterium login.");
        break;
      case 400: printTerminal("Invalid or unsupported workload action. Check the command and console version.", command); break;
      case 403:
        if (error.actionError === "grant-required") {
          printTerminal("This workload action is not enabled for the named target. Ask the console administrator to configure its exact grant.", command);
        } else if (error.actionError === "rbac-denied") {
          printTerminal("Kubernetes denied the operation. Check the console ServiceAccount permissions in this namespace.", command);
        } else {
          printTerminal("This operation is not allowed for the session or target.", command);
        }
        break;
      case 409:
        printTerminal(error.actionError === "restart-strategy" ?
          "This StatefulSet does not use an unpartitioned RollingUpdate. No restart was sent." :
          "The cluster state changed. Run the command again to review a fresh confirmation.", command);
        break;
      case 429: printTerminal("Too many requests. Try again later.", command); break;
      default:
        printTerminal(activeCommand?.committing ?
          "Change outcome is unknown. Check the " + workloadLabel(scoped) + " before trying again." : "Could not read the requested cluster state.", command);
    }
  }
}
function dismissAdminConfirmation(confirmed) {
  const pending = pendingAdminConfirmation;
  if (!pending) return;
  pendingAdminConfirmation = undefined;
  pending.finish(confirmed);
}
function confirmAdminChange(target, preview, signal) {
  if (signal.aborted) return Promise.resolve(false);
  const expiry = Date.parse(preview.expiresAt) - Date.now();
  const count = value => Number.isSafeInteger(value) && value >= 0 && value <= 2147483647;
  if (typeof preview.confirmation !== "string" || !/^[0-9a-f]{64}$/.test(preview.confirmation) ||
      !(expiry > 0 && expiry <= 60000) ||
      workloadKind(preview) !== workloadKind(target) || preview.action !== target.action ||
      preview.namespace !== target.namespace || preview.name !== target.name ||
      !count(preview.currentReplicas) || preview.replicas !== (target.replicas ?? preview.currentReplicas)) {
    throw new Error("Invalid preview");
  }
  const dialog = el("admin-confirm");
  el("admin-confirm-target").textContent = workloadLabel(target) + " " + target.namespace + "/" + target.name;
  el("admin-confirm-impact").textContent = target.action === "scale" ?
    "Scale replica count: " + preview.currentReplicas + " → " + preview.replicas :
    "Restart rollout. Desired replicas remain " + preview.currentReplicas + ". Running Pods may be replaced.";
  return new Promise(resolve => {
    const cancel = () => dismissAdminConfirmation(false);
    pendingAdminConfirmation = {finish(accepted) {
      clearTimeout(timer);
      signal.removeEventListener("abort", cancel);
      dialog.close();
      if (dockOpen()) cmdInput.focus();
      resolve(accepted);
    }};
    const timer = setTimeout(cancel, expiry);
    signal.addEventListener("abort", cancel, {once: true});
    dialog.showModal();
    el("admin-confirm-cancel").focus();
  });
}
el("admin-confirm").oncancel = event => { event.preventDefault(); dismissAdminConfirmation(false); };
el("admin-confirm").onclose = () => {
  if (!el("admin-confirm").open) dismissAdminConfirmation(false);
};
el("admin-confirm-cancel").onclick = () => dismissAdminConfirmation(false);
el("admin-confirm-form").onsubmit = event => { event.preventDefault(); dismissAdminConfirmation(true); };
async function requestAdminChange(target, command, signal) {
  const response = await request("/actions/prepare", signal, "POST", JSON.stringify(target));
  const preview = await response.json();
  if (signal.aborted || !admin) return;
  const confirmed = await confirmAdminChange(target, preview, signal);
  if (signal.aborted || !admin) return;
  if (!confirmed) {
    printTerminal("Confirmation canceled or expired. No change sent.", command);
    return;
  }
  if (Date.parse(preview.expiresAt) <= Date.now()) {
    printTerminal("Confirmation expired. No change sent.", command);
    return;
  }
  activeCommand.committing = true;
  const result = await (await request("/actions/confirm", signal, "POST",
    JSON.stringify({confirmation: preview.confirmation}))).json();
  if (signal.aborted) return;
  if (result.accepted !== true || workloadKind(result) !== workloadKind(target) || result.action !== target.action ||
      result.namespace !== target.namespace || result.name !== target.name || result.replicas !== preview.replicas) throw new Error("Unexpected action response");
  printTerminal(target.action === "scale" ? "Scale accepted. Watch the deployment for changes." :
    "Restart accepted. Watch the " + (workloadKind(target) === "statefulset" ? "StatefulSet" : "deployment") + " rollout.", command);
}

el("query-form").onsubmit = async event => {
  event.preventDefault();
  if (!composing && redirectInlineLogin(cmdInput.value)) return;
  if (activeCommand || composing || !cmdInput.value.trim()) return;
  const line = cmdInput.value;
  const command = {controller: new AbortController(), committing: false};
  activeCommand = command;
  const signal = command.controller.signal;
  syncComposer();
  try { await query(line, signal); }
  catch { if (!signal.aborted) printTerminal(tr("Could not run this command. Try again.")); }
  finally {
    if (activeCommand === command) {
      activeCommand = undefined;
      syncComposer();
      if (dockOpen() && document.activeElement === document.body) cmdInput.focus();
    }
  }
};
window.addEventListener("pagehide", () => {
  accountSession = undefined;
  clearAccountSettings();
  renderAccessAvailability();
  keyManagement = false;
  syncKeyPanel();
  interruptCommand();
  dismissAdminConfirmation(false);
  syncCaptureControl(false);
  inventoryRequest?.abort();
  clearLog();
  el("control-password").value = "";
  el("query").value = "";
  syncCompletion();
});
window.addEventListener("pageshow", e => { if (e.persisted && privateView) refresh(true); });
el("viewer-logout").onclick = async () => {
  el("viewer-logout").disabled = true;
  try {
    if (accountSession?.passwordSession) await consoleFetch(accountAuthPath, new AbortController().signal, "DELETE");
    else if (scopedPermissions) await consoleFetch("/ops/auth/key", new AbortController().signal, "DELETE");
    else await signOutViewer();
    location.replace("/sign-in");
  } catch {
    setNotice(tr("Sign-out failed. Try again."), true);
    el("viewer-logout").disabled = false;
  }
};
let committedMapExport, settingsExportRequest;

function syncSettingsExport() {
  const group = el("settings-export");
  group.hidden = !admin || settingsPage !== settingsPath;
  if (!group.hidden) return;

  settingsExportRequest?.abort();
  settingsExportRequest = undefined;
  el("settings-export-download").disabled = false;
  el("settings-export-status").textContent = "";
}

const exportAssetID = /^[a-z][a-z0-9-]{0,63}$/;
const exportObjectID = /^[A-Za-z0-9._:/-]{1,160}$/;
const exportGrantName = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/;
const exportReadPermissions = ["pods", "logs", "events", "deployments", "services"];

function exportList(value, max, accepts) {
  return Array.isArray(value) && value.length <= max ? value.filter(accepts) : [];
}

function exportEntries(value) {
  if (!value || typeof value !== "object" || Array.isArray(value)) return [];
  const entries = Object.entries(value);

  return entries.length <= 150 ? entries : [];
}

function exportMapSettings(text, style) {
  if (typeof text !== "string" || text.length > 48000 || !["simple", "detailed"].includes(style)) return;
  let saved;
  try { saved = JSON.parse(text); } catch { return; }
  if (!saved || saved.version !== 1) return;

  const asset = id => typeof id === "string" && exportAssetID.test(id);
  const knownKinds = ["pod", "node", "service", "ingress", "deployment", "statefulset", "daemonset",
    "replicaset", "job", "cronjob", "gateway", "httproute", "workload", "rollout"];
  const defaults = new Set(exportList(saved.defaultTypes, 150, asset));
  const typeAssets = Object.fromEntries(exportEntries(saved.typeAssets)
    .filter(([type, id]) => asset(type) && asset(id) && !defaults.has(type)));
  const objects = [];
  for (const [id, rule] of exportEntries(saved.objects)) {
    if (!exportObjectID.test(id) || Object.hasOwn(Object.prototype, id) ||
        !rule || typeof rule !== "object" || Array.isArray(rule)) continue;
    const hidden = rule.hidden === true;
    const replacement = asset(rule.asset) && rule.asset !== rule.autoAsset ? rule.asset : undefined;
    if (hidden || replacement) objects.push([id, { ...(hidden ? {hidden} : {}), ...(replacement ? {asset: replacement} : {}) }]);
  }

  return {style, config: {
    version: 1,
    hiddenKinds: exportList(saved.hiddenKinds, 150, kind => knownKinds.includes(kind)),
    hiddenTypes: exportList(saved.hiddenTypes, 150, asset),
    hiddenAssets: exportList(saved.hiddenAssets, 150, asset),
    typeAssets, objects: Object.fromEntries(objects),
  }};
}

function exportConsoleMetadata(value) {
  const knownAction = grant => {
    if (!grant || typeof grant.namespace !== "string" || !namespaceName.test(grant.namespace) ||
        typeof grant.name !== "string" || grant.name.length > 253 ||
        !/^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$/.test(grant.name)) return false;

    return (grant.kind === "deployment" && ["restart", "scale"].includes(grant.action)) ||
      (grant.kind === "statefulset" && grant.action === "restart");
  };

  return {
    namespaces: exportList(value.namespaces, 12, name => typeof name === "string" && namespaceName.test(name)),
    viewerLogSupport: value.viewerLogSupport === true,
    controlConfigured: value.controlConfigured === true,
    scopedReadsEnabled: value.scopedReadsEnabled === true,
    workloadGrants: exportList(value.workloadGrants, 64, knownAction)
      .map(({kind, namespace, name, action}) => ({kind, namespace, name, action})),
  };
}

function exportDelegatedGrants(value) {
  if (!Array.isArray(value?.items) || value.items.length > 64) return;
  return value.items.filter(grant => typeof grant?.name === "string" && exportGrantName.test(grant.name))
    .map(grant => ({
      name: grant.name,
      namespaces: exportList(grant.namespaces, 12, name => typeof name === "string" && namespaceName.test(name)),
      permissions: exportList(grant.permissions, 5, permission => exportReadPermissions.includes(permission)),
    }));
}

async function optionalExportMetadata(path, signal) {
  try {
    return await (await request(path, AbortSignal.any([signal, AbortSignal.timeout(2200)]))).json();
  } catch (error) {
    if (error.status === 401 || signal.aborted) throw error;
  }
}

async function downloadSettingsExport() {
  if (!admin || settingsPage !== settingsPath || settingsExportRequest) return;

  const active = new AbortController();
  settingsExportRequest = active;
  el("settings-export-download").disabled = true;
  const status = el("settings-export-status");
  status.textContent = tr("Preparing settings export…");
  try {
    const consoleConfig = await (await request("/settings-export", active.signal)).json();
    if (consoleConfig?.version !== 1) throw new Error("Unsupported settings export");
    const [capture, keys] = await Promise.all([
      optionalExportMetadata("/traffic-capture", active.signal),
      optionalExportMetadata("/keys", active.signal),
    ]);
    if (active.signal.aborted || !admin || settingsPage !== settingsPath) return;
    const config = {
      schema: "clusterium-settings",
      version: 1,
      console: exportConsoleMetadata(consoleConfig),
      browser: {language: prefs.language, showTraffic: prefs.traffic, mappingAvailable: Boolean(committedMapExport), map: committedMapExport},
      clusterCapture: typeof capture?.enabled === "boolean" ? {requestedEnabled: capture.enabled} : undefined,
      delegatedGrants: exportDelegatedGrants(keys),
    };
    const url = URL.createObjectURL(new Blob([JSON.stringify(config, null, 2) + "\n"], {type: "application/json"}));
    const link = node("a", "");
    link.href = url;
    link.download = "clusterium-settings.json";
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    status.textContent = tr("Settings export prepared.");
  } catch (error) {
    if (!active.signal.aborted) status.textContent = error.status === 401 || error.status === 403
      ? tr("Owner sign-in required to export settings.") : tr("Could not export settings. Try again.");
  } finally {
    if (settingsExportRequest === active) {
      settingsExportRequest = undefined;
      el("settings-export-download").disabled = false;
    }
  }
}

el("settings-export-download").onclick = downloadSettingsExport;

updatePreferences();
renderNamespaceOptions();
renderSettingsPage();
if (privateView) refresh(true);

async function signOutViewer() {
  const response = await fetch("/ops/auth/view", {
    method: "DELETE", headers: { "X-Clusterium-Console": "1" },
    credentials: "same-origin", redirect: "error",
    cache: "no-store", signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) {
    const error = new Error("Viewer authentication failed");
    error.status = response.status;
    throw error;
  }
}
