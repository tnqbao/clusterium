import assert from "node:assert/strict";
import test from "node:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import City from "../src/City";
import type { Entity } from "../src/live";

const entity = (name: string, attributes: Partial<Entity>): Entity => ({
  uid: name,
  name,
  kind: "Pod",
  phase: "Running",
  host_network: false,
  terminating: false,
  created: "",
  ...attributes,
});

const inventory = [
  entity("master", { kind: "Node" }),
  entity("node-2", { kind: "Node", control_plane: true }),
  entity("pod-1", { namespace: "demo", node_name: "master", control_plane: true }),
  entity("pod-2", { namespace: "demo", node_name: "node-2" }),
];

const render = (language: "en" | "vi", preferredMode: "node" | "namespace") =>
  renderToStaticMarkup(createElement(City, { language, preferredMode, entities: inventory, selected: null, onSelect: () => {} }));

test("only a Node with explicit role evidence displays the readable badge, alongside node name and count", () => {
  const html = render("en", "node");
  const master = html.match(/data-island-badge="node:master"[^>]*>(.*?)<\/div>/)?.[1];
  const control = html.match(/data-island-badge="node:node-2"[^>]*>(.*?)<\/div>/)?.[1];
  assert.ok(master);
  assert.match(master, />master<\/span>/);
  assert.doesNotMatch(master, /island-badge-role/);
  assert.match(control ?? "", />Control plane<\/span>.*>node-2<\/span>.*>1 pods<\/span>/);
  assert.doesNotMatch(html, />CP<\/span>/);
});

test("the role is translated and not shown in namespace grouping", () => {
  const translated = render("vi", "node");
  assert.match(translated, />Mặt phẳng điều khiển<\/span>/);
  assert.doesNotMatch(render("en", "namespace"), /island-badge-role/);
});

test("Pod-name control uses localized labels and help text", () => {
  assert.match(render("en", "node"), /title="Show Pod names when there is enough space"[^>]*>Pod names<\/button>/);
  assert.match(render("vi", "node"), /title="Hiện tên Pod khi đủ chỗ"[^>]*>Tên Pod<\/button>/);
});
