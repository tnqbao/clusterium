"""Build the Clusterium PostgreSQL asset in Blender. Run with WAREHOUSE_OUT set."""
import math
import os
from pathlib import Path

import bpy
from mathutils import Vector

OUT = Path(os.environ["WAREHOUSE_OUT"])
OUT.mkdir(parents=True, exist_ok=True)
NAME = "Clusterium PostgreSQL Warehouse"
previous_scene = bpy.context.window.scene
if NAME in bpy.data.scenes and previous_scene == bpy.data.scenes[NAME]:
    bpy.context.window.scene = next((s for s in bpy.data.scenes if s.name != NAME), None) or bpy.data.scenes.new("Scene")
if NAME in bpy.data.scenes:
    old = bpy.data.scenes[NAME]
    for obj in list(old.objects):
        if obj.get("clusterium_warehouse"):
            bpy.data.objects.remove(obj, do_unlink=True)
    bpy.data.scenes.remove(old)
scene = bpy.data.scenes.new(NAME)
bpy.context.window.scene = scene

asset = bpy.data.collections.new("WH · Export GLB")
studio = bpy.data.collections.new("WH · Review only")
scene.collection.children.link(asset)
scene.collection.children.link(studio)

def material(name, color, roughness=.72, metal=0.0):
    def linear(x):
        return x / 12.92 if x <= .04045 else ((x + .055) / 1.055) ** 2.4
    rgba = tuple(linear(int(color[i:i+2], 16) / 255) for i in (0, 2, 4)) + (1.0,)
    mat = bpy.data.materials.new("WH " + name)
    mat.diffuse_color = rgba
    mat.use_nodes = True
    bs = mat.node_tree.nodes.get("Principled BSDF")
    bs.inputs["Base Color"].default_value = rgba
    bs.inputs["Roughness"].default_value = roughness
    bs.inputs["Metallic"].default_value = metal
    return mat

M = {
    "blue": material("PostgreSQL blue", "336791", .53, .12),
    "steel": material("Dark steel", "273744", .62, .18),
    "concrete": material("Concrete", "B8C0C5"),
    "yellow": material("Industrial yellow", "E5B849"),
    "wood": material("Pallet wood", "D8C3A5"),
    "floor": material("Floor and contact shade", "8F9CA3"),
    "rubber": material("Rubber and recessed trim", "1C272D"),
}

# Group static faces with identical material. Only intentional moving assemblies
# retain independent pivots. Everything is grounded in the old GLB coordinates.
class Batch:
    def __init__(self, name, pivot=(0, 0, 0)):
        self.name = name
        self.pivot = Vector(pivot)
        self.v, self.f, self.m = [], [], []
    def shape(self, corners, faces, mat):
        base = len(self.v)
        self.v.extend(tuple(Vector(p) - self.pivot) for p in corners)
        self.f.extend(tuple(base + i for i in f) for f in faces)
        self.m.extend([mat] * len(faces))
    def profile(self, xy, z0, z1, mat):
        n = len(xy)
        points = [(x, y, z) for z in (z0, z1) for x, y in xy]
        faces = [tuple(reversed(range(n))), tuple(range(n, 2*n))]
        faces += [(i, (i+1)%n, (i+1)%n+n, i+n) for i in range(n)]
        self.shape(points, faces, mat)
    def box(self, x, y, z, w, d, h, mat, chamfer=0):
        x0,x1 = x-w/2,x+w/2
        y0,y1 = y-d/2,y+d/2
        c = min(chamfer, w*.24, d*.24)
        xy = [(x0,y0),(x1,y0),(x1,y1),(x0,y1)] if not c else [
            (x0+c,y0),(x1-c,y0),(x1,y0+c),(x1,y1-c),
            (x1-c,y1),(x0+c,y1),(x0,y1-c),(x0,y0+c)]
        self.profile(xy, z-h/2, z+h/2, mat)
    def decal_xy(self, x, y, z, w, d, mat):
        self.shape([(x-w/2,y-d/2,z),(x+w/2,y-d/2,z),(x+w/2,y+d/2,z),(x-w/2,y+d/2,z)],
                   [(0,1,2,3)],mat)
    def decal_xz(self, x, y, z, w, h, mat):
        self.shape([(x-w/2,y,z-h/2),(x+w/2,y,z-h/2),(x+w/2,y,z+h/2),(x-w/2,y,z+h/2)],
                   [(0,1,2,3)],mat)
    def decal_yz(self, x, y, z, d, h, mat):
        self.shape([(x,y+d/2,z-h/2),(x,y-d/2,z-h/2),(x,y-d/2,z+h/2),(x,y+d/2,z+h/2)],
                   [(0,1,2,3)],mat)
    def beam(self, a, b, width, mat, height=None):
        a,b = Vector(a),Vector(b)
        f = (b-a).normalized()
        d = f.cross(Vector((0,0,1)))
        if d.length < .001: d = f.cross(Vector((0,1,0)))
        d.normalize()
        u = d.cross(f).normalized()
        sides = [d*s*width/2+u*t*(height or width)/2 for s,t in [(-1,-1),(1,-1),(1,1),(-1,1)]]
        self.shape([center+offset for center in (b,a) for offset in sides],
            [(3,2,1,0),(4,5,6,7),(0,1,5,4),(1,2,6,5),(2,3,7,6),(3,0,4,7)],mat)
    def wheel(self, c, radius, depth, mat, n=10):
        x,y,z = c
        pts=[(x+side*depth/2,y+math.cos(2*math.pi*i/n)*radius,z+math.sin(2*math.pi*i/n)*radius)
             for side in (-1,1) for i in range(n)]
        faces=[tuple(reversed(range(n))),tuple(range(n,2*n))]
        faces.extend((i,(i+1)%n,(i+1)%n+n,i+n) for i in range(n))
        self.shape(pts,faces,mat)
    def finish(self):
        mesh = bpy.data.meshes.new(self.name)
        mesh.from_pydata(self.v, [], self.f)
        palette = list(dict.fromkeys(self.m))
        for m in palette: mesh.materials.append(M[m])
        for poly,m in zip(mesh.polygons,self.m): poly.material_index = palette.index(m)
        mesh.update()
        obj = bpy.data.objects.new(self.name, mesh)
        obj.location = self.pivot
        obj["clusterium_warehouse"] = True
        asset.objects.link(obj)
        return obj

floor = .19
shell = Batch("Warehouse architecture")
shell.box(0,.13,.095,9,5.22,.19,"concrete",.075)
shell.box(-2.48,-2.52,.095,3.94,.44,.19,"concrete",.035)
shell.decal_xy(0,.18,.193,8.68,4.9,"floor")
# Back and west are enclosed. The cutaway south-east corner exposes the floor.
shell.box(0,2.57,1.73,8.96,.24,3.12,"concrete")
shell.box(-4.33,.05,1.75,.28,4.88,3.12,"concrete")
shell.box(0,2.57,3.44,8.96,.22,.48,"blue")
shell.box(-4.36,.06,3.44,.24,4.88,.48,"blue")
for x in [-3.75,-2.25,-.75,.75,2.25,3.75]:
    shell.decal_xz(x,2.448,2.49,1.27,1.28,"blue")
for y in [-1.72,-.42,.88,2.05]:
    shell.decal_yz(-4.482,y,2.68,1.10,.58,"blue")
    shell.decal_yz(-4.483,y,2.66,.92,.035,"steel")
    shell.box(-4.20,y,2.42,.035,1.11,1.22,"blue")
# Two recessed bays face the street; the right bay is deliberately open.
for x,w in [(-4.39,.22),(-2.71,.29),(-1.04,.24)]:
    shell.box(x,-2.43,1.16,w,.30,1.96,"concrete")
shell.box(-2.73,-2.39,2.56,3.54,.21,.67,"blue")
shell.box(-2.73,-2.39,3.23,3.54,.23,.65,"blue")
shell.box(-2.70,-2.55,2.23,3.60,.24,.10,"steel",.023)
shell.box(-2.73,-2.53,2.43,3.54,.05,.035,"concrete")
# Half-panels on the cutaway edges keep the footprint legible without blocking racks.
shell.box(4.38,1.68,.52,.22,1.89,.67,"concrete")
shell.box(4.38,1.68,.89,.24,1.89,.11,"blue")
shell.box(.18,-2.34,.37,1.1,.26,.34,"concrete")
# Thin lifted roof with a shallow sawtooth/plenum at the covered wing.
shell.box(-2.96,.09,3.92,3.08,5.13,.18,"blue")
shell.box(1.48,2.06,3.92,5.96,1.26,.18,"blue")
for x in [-4.31,-3.81,-3.31,-2.81,-2.31,-1.81,-1.46]:
    shell.box(x,.08,4.018,.033,5.02,.036,"steel")
for x in [-1.30,-.67,-.04,.59,1.22,1.85,2.48,3.11,3.74,4.37]:
    shell.box(x,2.06,4.018,.030,1.17,.036,"steel")
shell.box(-1.43,-.05,3.72,.12,5.07,.24,"steel")
shell.box(1.49,1.44,3.72,6.02,.115,.24,"steel")
# Intake housings and roof louvers stay inside the original height envelope.
for x in [-3.68,-2.57]:
    shell.box(x,1.65,4.059,.76,.55,.162,"steel",.045)
    for dx in [-.22,0,.22]:
        shell.box(x+dx,1.655,4.124,.055,.46,.032,"floor")
shell.box(-3.15,.62,4.064,1.87,.35,.152,"floor",.045)
# Exposed truss ends and steel uprights, with a deliberately clear camera opening.
for x,y in [(-4.31,-2.28),(-1.50,-2.29),(-1.50,1.38),(4.31,1.40),(4.31,2.46)]:
    shell.box(x,y,1.99,.135,.135,3.60,"steel")
    shell.box(x,y,3.68,.24,.24,.08,"steel")
for y in [.71,1.46]:
    shell.beam((-1.44,y,3.55),(4.32,y,3.55),.124,"steel")
shell.beam((-1.43,-2.26,3.57),(-1.43,1.46,3.57),.116,"steel")
shell.beam((4.30,.71,3.57),(4.30,1.46,3.57),.116,"steel")
shell.beam((4.30,1.40,2.82),(4.30,.71,3.59),.078,"steel")
for x0,x1 in [(-1.34,-.20),(.37,1.55),(2.05,3.22)]:
    shell.beam((x0,1.44,3.55),(x1,1.44,3.80),.075,"steel")
# Flush bollards frame the shutters; a small pedestrian protection section at the open dock.
for x in [-4.34,-2.85,-2.59,-1.19,1.08,3.68]:
    y = -2.68 if x < 0 else -2.36
    shell.box(x,y,.46,.115,.12,.62,"yellow",.024)
for x in [3.95,4.27]:
    shell.box(x,-1.66,.45,.09,.10,.51,"yellow")
shell.beam((3.95,-1.66,.64),(4.27,-1.66,.64),.086,"yellow")
# Floor markings: lane border and short crosswalk on the clear loading apron.
for x in [1.19,3.47]:
    for y in [-1.89,-1.23,-.57,.07]:
        shell.decal_xy(x,y,.199,.047,.46,"yellow")
for x in [-.54,-.31,-.08,.15,.38]:
    shell.decal_xy(x,-1.49,.199,.11,.42,"yellow")
for x in [-3.62,-1.91]:
    shell.decal_xy(x,-2.20,.199,1.25,.042,"yellow")

# Two distinct rows with an unobstructed center aisle and a fork lane.
def rack(x,y, bay, rear=False):
    w,d = (1.00,.59) if rear else (.92,.60)
    for sx in (-1,1):
        for sy in (-1,1):
            shell.box(x+sx*w*.49,y+sy*d*.48,1.32,.059,.058,2.24,"steel")
    for i,h in enumerate([.42,1.12,1.82] if rear else [.42,1.08]):
        shell.box(x,y,h,w+.03,d,.066,"steel")
        shell.box(x,y-d/2,h+.01,w+.04,.028,.09,"yellow")
        widths = [.72] if (i+bay)%3==1 else [.34,.38]
        for j,cw in enumerate(widths):
            cx=x if len(widths)==1 else x+(-.204 if j==0 else .206)
            if i==2 and (j+bay)%4==1: continue
            ch=.315 if (bay+i+j)%3 else .44
            support = .034
            if cw > .6:
                shell.box(cx,y,h+.048,cw+.025,.43,.03,"wood")
                support = .063
            shell.box(cx,y,h+support+ch/2,cw,.41,ch,"wood",.02 if not rear else 0)
            if (i+j+bay)%2==0:
                shell.decal_xz(cx,y-.206,h+.17,cw*.24,.079,"concrete")

for bay,x in enumerate([-1.08,.02,1.12,2.22,3.32]):
    rack(x,.93,bay,True)
for bay,x in enumerate([-1.08,-.03],5):
    rack(x,-.87,bay)
shell.finish()

# Each shutter has its own top rail pivot. Static geometry is joined per assembly,
# so future door animation doesn't require rebuilding the warehouse shell.
for bay,x in enumerate([-3.53,-1.88],1):
    door=Batch("Roller door %02d" % bay,(x,-2.48,2.05))
    door.box(x,-2.489,1.115,1.40,.052,1.84,"steel")
    for z in [.31,.60,.89,1.18,1.47,1.76,2.02]:
        door.decal_xz(x,-2.516,z,1.36,.038,"floor")
    door.box(x,-2.541,.33,.22,.041,.065,"blue")
    door.finish()
    marker=Batch("Dock status light %02d (unlit)" % bay,(x+.57,-2.56,2.35))
    marker.box(x+.57,-2.57,2.35,.138,.078,.195,"rubber",.023)
    marker.decal_xz(x+.57,-2.611,2.37,.066,.065,"yellow")
    marker.finish()

def staging_pallet(label,x,y):
    stage=Batch(label,(x,y,floor))
    for xx in [x-.28,x,x+.28]:
        stage.box(xx,y,.219,.079,.59,.057,"wood")
    stage.box(x,y,.274,.75,.60,.049,"wood",.016)
    for dx in [-.17,.17]:
        stage.box(x+dx,y,.493,.313,.51,.382,"wood",.025)
        stage.box(x+dx,y-.257,.523,.095,.006,.075,"concrete")
    stage.finish()

staging_pallet("Staging pallet A", .94, 1.93)
staging_pallet("Staging pallet B", 3.86, .48)
# Geometry is parked. The original runtime only recognizes Forklift/Fork tine
# as an illustrative cycle. There are no embedded GLB animation channels.
def forklift(cx,cy):
    f=Batch("Forklift parked",(cx,cy,floor))
    def q(x,y,z,w,d,h,m,c=0): f.box(cx+x,cy+y,floor+z,w,d,h,m,c)
    q(0,.04,.27,.88,1.28,.33,"yellow",.085)
    q(0,.48,.42,.81,.41,.40,"yellow",.11)
    q(0,.36,.58,.61,.20,.083,"rubber",.04)
    q(0,-.26,.64,.48,.28,.10,"steel",.025)
    q(0,.20,.69,.34,.26,.16,"rubber",.035)
    q(0,.311,.77,.32,.073,.26,"rubber",.025)
    for sx in [-1,1]:
        for dy in [-.43,.43]:
            yy=cy+dy
            f.wheel((cx+sx*.435,yy,floor+.205),.205,.165,"rubber",8)
            f.wheel((cx+sx*.524,yy,floor+.205),.101,.025,"floor",8)
        for dy in [-.30,.33]:
            q(sx*.34,dy,1.03,.064,.064,.93,"steel")
        q(sx*.26,-.65,.67,.076,.086,1.19,"steel")
        q(sx*.26,-.71,.67,.035,.032,1.07,"floor")
        q(sx*.369,-.51,.444,.10,.072,.078,"concrete")
    q(0,-.013,1.51,.78,.83,.083,"steel",.048)
    for d in [-.24,0,.24]:
        q(0,d,1.559,.62,.071,.022,"floor")
    q(0,-.694,1.215,.61,.117,.071,"steel")
    q(0,-.378,.88,.215,.09,.05,"rubber",.02)
    f.finish()
    t=Batch("Fork tine carriage",(cx,cy-.723,floor))
    t.box(cx,cy-.73,floor+.28,.66,.109,.157,"steel")
    for sx in [-1,1]:
        t.box(cx+sx*.206,cy-.996,floor+.120,.095,.487,.071,"steel",.017)
    t.finish()
forklift(2.31,-.36)

# One textured quad on an enamel sign, unchanged official Slonik artwork.
badge=Batch("Enamel PostgreSQL badge")
badge.box(-2.74,-2.522,2.71,.81,.061,.84,"rubber",.045)
badge.box(-2.74,-2.556,2.71,.73,.019,.753,"concrete",.036)
badge.finish()
image = bpy.data.images.load(str(Path(__file__).parent/"sources"/"postgresql-elephant64.png"),check_existing=True)
image.pack()
logo=material("Official Slonik plate","FFFFFF")
bs=logo.node_tree.nodes.get("Principled BSDF")
texture=logo.node_tree.nodes.new("ShaderNodeTexImage")
texture.image=image
logo.node_tree.links.new(texture.outputs["Color"],bs.inputs["Base Color"])
logo.node_tree.links.new(texture.outputs["Alpha"],bs.inputs["Alpha"])
if hasattr(logo,"surface_render_method"): logo.surface_render_method="DITHERED"
cx,cy,cz=-2.74,-2.569,2.71
w,h=.575*(image.size[0]/image.size[1]),.575
plane=bpy.data.meshes.new("Slonik plaque geometry")
plane.from_pydata([(cx-w/2,cy,cz-h/2),(cx+w/2,cy,cz-h/2),
                  (cx+w/2,cy,cz+h/2),(cx-w/2,cy,cz+h/2)],[],[(0,1,2,3)])
plane.materials.append(logo)
uv=plane.uv_layers.new(name="UVMap")
for loop,coord in zip(uv.data,[(0,0),(1,0),(1,1),(0,1)]): loop.uv=coord
logo_obj=bpy.data.objects.new("PostgreSQL official Slonik",plane)
logo_obj["clusterium_warehouse"] = True
asset.objects.link(logo_obj)

def studio_link(obj):
    obj["clusterium_warehouse"]=True
    studio.objects.link(obj)
    return obj

def camera(name, loc, target, scale):
    data=bpy.data.cameras.new(name)
    obj=studio_link(bpy.data.objects.new(name,data))
    obj.location=loc
    obj.rotation_euler=(Vector(target)-obj.location).to_track_quat('-Z','Y').to_euler()
    data.type='ORTHO'; data.ortho_scale=scale
    return obj

def light(name, loc, target, energy, size, color):
    data=bpy.data.lights.new(name,'AREA')
    obj=studio_link(bpy.data.objects.new(name,data))
    obj.location=loc
    obj.rotation_euler=(Vector(target)-obj.location).to_track_quat('-Z','Y').to_euler()
    data.energy=energy
    data.shape='DISK';data.size=size;data.color=color

ground=bpy.data.meshes.new("Review ground")
ground.from_pydata([(-200,-200,-.017),(200,-200,-.017),(200,200,-.017),(-200,200,-.017)],[],[(0,1,2,3)])
ground.materials.append(material("Preview ground","334652"))
studio_link(bpy.data.objects.new("Review ground",ground))
world=bpy.data.worlds.new("WH review world")
world.use_nodes=True
world.node_tree.nodes.get("Background").inputs["Color"].default_value=(.32,.40,.48,1)
world.node_tree.nodes.get("Background").inputs["Strength"].default_value=.34
scene.world=world
light("Soft key",(2,-6,14),(0,0,0),2350,8,(1,.91,.80))
light("Roof rim",(1,8,9),(0,0,1),1300,7,(.72,.86,1))
light("Front fill",(-7,-4,6),(0,0,1),680,6,(.91,.96,1))
scene.camera=camera("01 Clusterium isometric",(9.6,-12.4,14.7),(0,0,1.65),12.65)
camera("02 Dock elevation",(-6.4,-15,7.6),(0,-.3,1.55),11.9)
camera("03 Rack and cutaway",(7.3,-6.3,16),(0,.20,1.40),13.0)
scene.render.engine='CYCLES'
scene.cycles.samples=12
scene.cycles.use_denoising=True
scene.render.resolution_x=840
scene.render.resolution_y=690
scene.render.resolution_percentage=100
scene.render.image_settings.file_format="PNG"
scene.view_settings.view_transform="AgX"
try: scene.view_settings.look="AgX - Medium High Contrast"
except (TypeError, ValueError): pass
# Export just the authored asset. Review lights and camera never enter the GLB.
bpy.ops.object.select_all(action="DESELECT")
for obj in asset.objects: obj.select_set(True)
bpy.context.view_layer.objects.active=next(iter(asset.objects))
bpy.ops.export_scene.gltf(filepath=str(OUT/"database.glb"),export_format="GLB",
    use_selection=True,use_active_scene=True,export_yup=True,export_animations=False,
    export_cameras=False,export_lights=False,export_image_format="AUTO")
bpy.data.libraries.write(str(OUT/"postgresql-warehouse.blend"), {scene}, fake_user=True, compress=True)
print("Saved", OUT, len(asset.objects), "asset objects")
