"""Rebuild Clusterium's CoreDNS directory station in Blender. Set DNS_OUT."""
import math
import os
from pathlib import Path

import bpy
from mathutils import Vector

out = Path(os.environ["DNS_OUT"])
out.mkdir(parents=True, exist_ok=True)
scene = bpy.data.scenes.new("Clusterium CoreDNS Directory Center")
bpy.context.window.scene = scene
asset = bpy.data.collections.new("DNS export")
scene.collection.children.link(asset)

colors = {
    "stone":"D5D8DF", "plinth":"9298A3", "steel":"303B4D", "roof":"465AA8",
    "accent":"7859B8", "glass":"649CAE", "cyan":"78C5CE",
}
verts = []
faces = []
slots = []
keys = list(colors)

def prism(points, bottom, top, color):
    i = len(verts)
    n = len(points)
    verts.extend((x, y, z) for z in (bottom, top) for x, y in points)
    faces.extend([tuple(i+k for k in reversed(range(n))), tuple(i+n+k for k in range(n))])
    faces.extend((i+k,i+(k+1)%n,i+n+(k+1)%n,i+n+k) for k in range(n))
    slots.extend([keys.index(color)]*(n+2))

def box(x,y,z,w,d,h,color,ch=0):
    a,b,c,e = x-w/2,x+w/2,y-d/2,y+d/2
    p = [(a,c),(b,c),(b,e),(a,e)] if not ch else [
        (a+ch,c),(b-ch,c),(b,c+ch),(b,e-ch),(b-ch,e),(a+ch,e),(a,e-ch),(a,c+ch)]
    prism(p,z,z+h,color)

# Match published GLB extrema, bottom-center origin, and glTF +Z facade.
box(0,0,0,6.8,5.7,.18,"plinth",.17)
box(-.66,.29,.18,4.61,3.64,.15,"steel",.09)
box(-.66,.29,.31,4.46,3.49,2.37,"stone",.11)
box(-.66,.29,2.65,4.68,3.78,.17,"steel",.15)
box(-.66,.29,2.82,4.64,3.73,.16,"roof",.11)
# Stepped roof with static HVAC and horizontal louvers.
box(-.92,.78,2.98,3.44,2.2,.09,"steel",.1)
box(-.92,.78,3.07,3.30,2.10,.09,"roof",.11)
box(-1.39,.78,3.16,1.15,.85,.31,"plinth",.07)
box(-1.39,.78,3.47,1.17,.88,.05,"steel",.06)
for x in [-1.79,-1.63,-1.47,-1.31,-1.15,-.99]:
    box(x,.78,3.52,.059,.63,.031,"roof")
# First floor: glass lobby beside a recessed electronic lookup panel.
box(.51,-1.48,.32,1.45,.13,1.10,"steel",.045)
box(.51,-1.552,.37,1.27,.019,1.00,"glass",.028)
box(.51,-1.568,.39,.040,.018,.93,"steel")
box(.67,-1.59,.79,.14,.045,.052,"cyan",.01)
box(.51,-1.70,.18,1.68,.46,.09,"stone",.043)
box(.51,-1.64,1.40,1.68,.43,.088,"accent",.035)
box(-1.541,-1.495,.49,1.88,.16,.90,"accent",.055)
box(-1.541,-1.583,.58,1.71,.027,.72,"steel",.04)
# The panel is a baked directory mock, not a session counter or a live display.
box(-2.13,-1.603,1.12,.27,.018,.041,"cyan")
box(-1.76,-1.603,1.12,.30,.018,.041,"cyan")
box(-1.34,-1.603,1.12,.43,.018,.041,"cyan")
for z,w in [(.94,.61),(.80,.46),(.665,.56)]:
    box(-1.84,-1.603,z,w,.018,.040,"cyan")
    box(-1.31,-1.603,z,.13,.018,.040,"plinth")
    box(-1.075,-1.603,z,.24,.018,.040,"cyan")
# An uninterrupted concrete belt separates the two floors.
box(-.66,.29,1.48,4.57,3.58,.105,"steel",.10)
box(-.66,-1.513,1.51,4.20,.032,.045,"accent")
# Upper floor: long glazed wall, fine mullions and continuations on the east wall.
box(-.66,-1.466,1.72,3.93,.065,.71,"steel",.031)
box(-.66,-1.509,1.78,3.79,.024,.58,"glass")
for x in [-2.18,-1.57,-.96,-.35,.26,.87]:
    box(x,-1.53,1.75,.039,.028,.64,"plinth")
box(-.66,-1.533,2.28,3.85,.035,.058,"accent")
box(1.58,.29,1.72,.053,2.88,.71,"steel",.02)
box(1.617,.29,1.78,.021,2.73,.58,"glass")
for y in [-.75,-.11,.53,1.17]:
    box(1.634,y,1.76,.022,.043,.62,"plinth")
box(1.634,.29,2.28,.032,2.76,.058,"accent")
for y in [-.56,.28,1.12]:
    box(1.587,y,.68,.065,.53,.46,"steel",.023)
    for z in [.77,.89,1.01]:
        box(1.633,y,z,.047,.40,.035,"roof")
# Open coordinate globe, bolted to the roof; no texture or movement.
box(.18,1.09,3.16,.53,.45,.10,"steel",.07)
box(.18,1.09,3.26,.26,.25,.11,"accent",.038)
def grid_ring(center,u,v,r,color,steps):
    n=tuple(u[1]*v[2]-u[2]*v[1] if j==0 else
            u[2]*v[0]-u[0]*v[2] if j==1 else
            u[0]*v[1]-u[1]*v[0] for j in range(3))
    start=len(verts)
    radius=.025
    for i in range(steps):
        a=math.tau*i/steps
        d=tuple(u[j]*math.cos(a)+v[j]*math.sin(a) for j in range(3))
        for k in range(4):
            a2=math.tau*k/4
            verts.append(tuple(center[j]+d[j]*(r+radius*math.cos(a2))+n[j]*radius*math.sin(a2) for j in range(3)))
    for i in range(steps):
        for k in range(4):
            faces.append(tuple(start+v for v in (i*4+k,((i+1)%steps)*4+k,((i+1)%steps)*4+(k+1)%4,i*4+(k+1)%4)))
            slots.append(keys.index(color))

cx,cy,cz=.18,1.09,3.81
for offset,col in [(0,"cyan"),(.295,"accent"),(-.295,"accent")]:
    grid_ring((cx,cy,cz+offset),(1,0,0),(0,1,0),math.sqrt(.59**2-offset**2),col,16)
for yaw in [.24,.24+math.pi/3,.24+2*math.pi/3]:
    grid_ring((cx,cy,cz),(math.cos(yaw),math.sin(yaw),0),(0,0,1),.59,"cyan",16)

# A side utility panel breaks the rear wall without changing the silhouette.
box(-1.28,2.047,.64,1.64,.040,.94,"roof",.03)
box(-1.28,2.074,.71,1.49,.028,.78,"steel",.02)
for z in [.81,.99,1.17,1.35]:
    box(-1.28,2.095,z,1.22,.022,.042,"plinth")
box(-2.905,.77,.59,.084,.62,1.36,"roof",.03)
box(-2.957,.77,.73,.032,.52,1.08,"accent",.02)

mesh = bpy.data.meshes.new("CoreDNS directory station mesh")
mesh.from_pydata(verts, [], faces)
mesh.update()
obj = bpy.data.objects.new("CoreDNS directory station", mesh)
asset.objects.link(obj)
def mat(name, hexval):
    def linear(v):
        return v/12.92 if v <= .04045 else ((v+.055)/1.055)**2.4
    m=bpy.data.materials.new("DNS "+name)
    rgba=tuple(linear(int(hexval[i:i+2],16)/255) for i in (0,2,4))+(1,)
    m.diffuse_color=rgba
    m.use_nodes=True
    node=next(n for n in m.node_tree.nodes if n.type=="BSDF_PRINCIPLED")
    node.inputs["Base Color"].default_value=rgba
    node.inputs["Roughness"].default_value=.84
    return m

for key,val in colors.items():
    mesh.materials.append(mat(key,val))
for poly,slot in zip(mesh.polygons,slots):
    poly.material_index=slot
for other in bpy.context.selected_objects:
    other.select_set(False)
obj.select_set(True)
bpy.context.view_layer.objects.active=obj
bpy.ops.export_scene.gltf(filepath=str(out/"coredns-directory.glb"),export_format="GLB",use_active_scene=True,collection=asset.name,export_animations=False)

def point(o,target):
    o.rotation_euler=(Vector(target)-o.location).to_track_quat("-Z","Y").to_euler()
def camera(name,location,target,scale):
    data=bpy.data.cameras.new(name)
    data.type="ORTHO"
    data.ortho_scale=scale
    o=bpy.data.objects.new(name,data)
    scene.collection.objects.link(o)
    o.location=location
    point(o,target)
    return o
front=camera("01 Map isometric",(9,-13,14),(0,0,1.58),10.3)
rear=camera("02 Reverse roof and mast",(-10,12,10),(0,0,1.63),10.1)
for name,xyz,power,size in [
    ("Key",(1,-6,10),2100,7),("Rim",(4,5,9),1650,6),("Fill",(-6,-2,7),900,6)]:
    data=bpy.data.lights.new(name,"AREA")
    data.energy=power
    data.size=size
    o=bpy.data.objects.new(name,data)
    scene.collection.objects.link(o)
    o.location=xyz
    point(o,(0,0,1))
bpy.ops.mesh.primitive_plane_add(size=200,location=(0,0,-.025))
ground=bpy.context.object
ground.name="Preview ground, excluded from GLB"
ground.data.materials.append(mat("preview ground","B7BAC0"))
scene.world=bpy.data.worlds.new("DNS studio")
scene.world.use_nodes=True
next(n for n in scene.world.node_tree.nodes if n.type=="BACKGROUND").inputs["Strength"].default_value=.33
scene.render.engine="CYCLES"
scene.cycles.samples=12
scene.cycles.use_denoising=True
scene.render.resolution_x=720
scene.render.resolution_y=720
scene.render.resolution_percentage=100
scene.render.image_settings.file_format="PNG"
scene.camera=front
for a in bpy.context.screen.areas:
    if a.type=="VIEW_3D":
        a.spaces.active.region_3d.view_perspective="CAMERA"
bpy.data.libraries.write(str(out/"coredns-directory.blend"), {scene}, fake_user=True, compress=True)
print("DNS_BUILD",len(verts),len(faces),out)
