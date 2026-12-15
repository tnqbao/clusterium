export type MapLanguage = "en" | "vi";

const vietnamese: Readonly<Record<string, string>> = {
  "Resource kind": "Loại tài nguyên",
  "Group map by": "Nhóm bản đồ theo",
  "By node": "Theo node",
  "By namespace": "Theo namespace",
  "Find namespace": "Tìm namespace",
  "All namespaces": "Tất cả namespace",
  "Filter by namespace": "Lọc theo namespace",
  "Search name, UID, IP, node...": "Tìm tên, UID, IP, node...",
  "Search entities, flows, or agents": "Tìm tài nguyên, luồng hoặc agent",
  "Filters and cluster counts": "Bộ lọc và thống kê cluster",
  "Cluster topology map": "Bản đồ cluster",
  "3D city camera controls": "Điều khiển góc nhìn 3D",
  "3D WebGL view unavailable.": "Không mở được bản đồ WebGL 3D.",
  "Zoom in": "Phóng to",
  "Zoom out": "Thu nhỏ",
  "Reset": "Đặt lại",
  "Reset view": "Đặt lại góc nhìn",
  "Fit isometric camera to cluster islands": "Căn góc nhìn cho vừa bản đồ cluster",
  "Control plane": "Control plane",
  "Pause illustrative model motion; it does not represent network traffic": "Tạm dừng chuyển động minh họa, không ảnh hưởng traffic mạng",
  "Reduced motion": "Giảm chuyển động",
  "Resume motion": "Tiếp tục chuyển động",
  "Pause motion": "Tạm dừng chuyển động",
  "No matching cluster entities in current view.": "Không có tài nguyên phù hợp trong chế độ xem này.",
  "Running": "Đang chạy",
  "Pending": "Đang chờ",
  "Succeeded": "Hoàn tất",
  "Failed": "Thất bại",
  "Terminating": "Đang dừng",
  "Unknown": "Không rõ",
};

export function mapText(language: MapLanguage, label: string) {
  return language === "vi" && Object.hasOwn(vietnamese, label) ? vietnamese[label] : label;
}
