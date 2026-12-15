import { publicPath } from "../src/public-path";
import type { Metadata } from "next";
import type { ReactNode } from "react";
import "./globals.css";

export const metadata: Metadata = {
  title: "Clusterium",
  description:
    "Read-only Kubernetes cluster topology, inventory, pod-level flows, and agent telemetry.",
  icons: {
    icon: `${publicPath}/clusterium-icon.png`,
  },
};

export default function RootLayout({
  children,
}: Readonly<{
  children: ReactNode;
}>) {
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
