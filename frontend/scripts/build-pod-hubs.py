"""Generate the Clusterium Redis and Kafka models with Blender in background mode.

Example: blender -b --factory-startup -t 2 --python frontend/scripts/build-pod-hubs.py -- redis --out /tmp/clusterium-hubs --render
Source units: metres; Blender -Y is street-facing glTF +Z.
"""
import argparse
from collections import defaultdict
import json
import math
from pathlib import Path
import struct
import sys

import bpy
from mathutils import Matrix, Vector

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('model', choices=('redis', 'kafka'))
parser.add_argument('--out', type=Path, required=True, help='Output directory for GLB and manifest entry')
parser.add_argument('--render', action='store_true')
options = parser.parse_args(sys.argv[sys.argv.index('--') + 1:] if '--' in sys.argv else [])
model = options.model
out = options.out.resolve()
if not bpy.app.background:
    raise RuntimeError('Headless only: do not run this in a live user scene')
out.mkdir(parents=True, exist_ok=True)
bpy.ops.wm.read_factory_settings(use_empty=True)

# Linear RGB. Frame, roof, ivory, paving, kraft, brick and safety colors follow
# Clusterium's city palette; the mint bus and ink-blue post fascia are distinct.
palette = {
    'paving': (.42,.43,.42), 'ivory': (.83,.84,.79), 'trim': (.91,.87,.75),
    'brick': (.63,.105,.067), 'apricot': (.92,.31,.11), 'safety': (.91,.57,.085),
    'slate': (.125,.19,.215), 'frame': (.25,.32,.34), 'basalt': (.035,.065,.084),
    'pine': (.027,.21,.17), 'jade': (.045,.40,.28), 'mint': (.20,.83,.54),
    'glass': (.056,.20,.26), 'blue': (.08,.27,.54), 'kraft': (.64,.385,.185),
    'ink': (.045,.10,.22), 'aqua': (.105,.515,.535), 'cream': (.77,.72,.62),
}
# Batch the whole building by material; no textures or hidden duplicate objects.
batches = defaultdict(lambda: ([], []))
def add(key, coords, faces):
    verts, inds = batches[key]
    n = len(verts)
    verts.extend(coords)
    inds.extend([tuple(n + i for i in face) for face in faces])

def prism(key, contour, floor, height, transform=None):
    # Counterclockwise plan, flat top. Concave outlines are triangulated by glTF export.
    coords = [(x, y, floor + up) for up in (0, height) for x,y in contour]
    if transform is not None:
        coords = [tuple(transform @ Vector(v)) for v in coords]
    n = len(contour)
    faces = [tuple(reversed(range(n))), tuple(range(n, n+n))]
    for i in range(n):
        j = (i+1)%n
        faces.append((i,j,j+n,i+n))
    add(key, coords, faces)

def box(key, x,y,z, w,d,h, bevel=0, transform=None):
    a,b = w/2,d/2
    c = min(bevel,a*.85,b*.85)
    plan = [(-a,-b),(a,-b),(a,b),(-a,b)]
    if c:
        plan = [(-a+c,-b),(a-c,-b),(a,-b+c),(a,b-c),(a-c,b),(-a+c,b),(-a,b-c),(-a,-b+c)]
    prism(key, [(x+s,y+t) for s,t in plan], z-h/2, h, transform)

def memory():
    # Flush base, cantilevered dispatch hall and a low band of cut-glass doors.
    box('paving',0,0,.10, 8.5,5.75,.20,.38)
    box('slate',0,.20,.39,7.9,4.87,.38,.24)
    box('brick',0,.20,1.16,7.74,4.73,1.38,.24)
    box('basalt',0,.20,1.88,8,4.90,.22,.30)
    box('ivory',0,.20,2.09,8.22,5.04,.26,.37)
    box('slate',0,.20,2.235,7.81,4.69,.08,.23)
    # Architectural cue for a bus: a high-speed light strip feeding bays from a
    # central exchange. Glass and headers are recessed under the canopy.
    box('basalt',-.65,-2.182,1.05,5.3,.09,1.16)
    for i in range(4):
        x=-2.555+i*1.27
        box('glass',x,-2.251,1.035,1.095,.064,.874)
        box('mint',x,-2.291,1.441,.96,.028,.069)
        box('frame',x,-2.292,.84,.055,.04,.52)
        box('trim',x,-2.486,.319,1.14,.51,.235)
    box('ivory',-.65,-2.40,1.67,5.57,.67,.16,.075)
    box('apricot',-.65,-2.752,1.666,5.23,.05,.088)
    # Twin speed arrows; no text or raster/logo dependency.
    for u in (2.28,2.88):
        transform = Matrix.Translation((u,-2.18,1.15)) @ Matrix.Rotation(math.pi/2,4,'X')
        prism('trim',[(-.23,-.42),(.068,-.42),(.42,0),(.068,.42),(-.23,.42),(.111,0)],0,.079,transform)
    for side in (-1,1):
        box('basalt',side*3.875,.40,1.15,.08,3.30,.9)
        for y in (-.83,-.23,.37,.97,1.57):
            box('frame',side*3.942,y,1.15,.07,.14,.82)
        box('mint',side*3.919,.40,1.70,.034,3.30,.071)
    # Three DIMM banks. Raised, tilted cards expose their faces from the town
    # camera. Each board seats into a physical rail with end capture latches.
    for row in range(3):
        y=-1.62 + row*1.44
        z=2.36 + row*.16
        box('basalt',0,y+.04,(2.25+z)/2,7.01,.42,z-2.25+.105,.081)
        for side in (-1,1):
            box('ivory',side*3.42,y+.24,(2.25+z+.68)/2,.38,.64,z+.68-2.25,.09)
            box('apricot',side*3.42,y+.24,z+.715,.39,.66,.12,.09)
        # +Y vector tilted backwards so the positive face looks toward -Y, +Z.
        t=Matrix.Translation((0,y,z)) @ Matrix.Rotation(math.radians(51),4,'X')
        box('jade',0,.786,0,6.57,1.63,.158,.12,t)
        box('pine',0,.88,.094,6.42,1.04,.075,0,t)
        box('mint',0,1.526,.085,6.13,.064,.038,0,t)
        for i in range(6):
            x=(i-2.5)*1.011
            box('basalt',x,.907,.185,.823,.812,.152,0,t)
        for i in range(12):
            x=(i-5.5)*.506
            if i == 5: continue
            box('safety',x,.177,.101,.33,.223,.043,0,t)
        # A readable module face when the scene rotates to the back side.
        for i in range(3):
            box('pine',(i-1)*1.94,.89,-.096,1.61,.885,.075,0,t)

def postal():
    # Kafka: three parallel mail runs feed a durable, indexed archive. The blue
    # headhouse and large folded envelope identify a post exchange from afar.
    box('paving',0,0,.10,9.35,6.0,.20,.35)
    box('ivory',0,1.25,.40,9.03,3.23,.40,.16)
    # Low brick plinth and raised indigo office to left of sorting floor.
    box('ink',-3.14,.26,2.14,2.58,4.74,3.88,.14)
    box('blue',-3.14,.26,3.34,2.67,4.83,1.44,.13)
    box('ivory',-3.14,.26,4.13,2.86,4.97,.19,.17)
    box('ink',-3.14,.26,4.268,2.53,4.63,.12,.145)
    # Dimensional enamel mail sign, solid ivory envelope with a blue V fold.
    def envelope(x, y, z, scale, face='ivory', fold='ink'):
        t=Matrix.Translation((x,y,z)) @ Matrix.Rotation(math.pi/2,4,'X') @ Matrix.Scale(scale,4)
        box(face,0,0,.026,1.87,.98,.095,.066,t)
        prism(fold, [(-.945,.53),(-.945,.366),(0,-.236),(.945,.366),(.945,.53),(0,-.066)], .076, .019,t)
    envelope(-3.14,-2.187,3.35,1.05)
    # Clearly readable from the reverse street orientation, too.
    box('aqua',-3.14,2.69,3.35,1.9,.064,.93)
    for x in (-3.7,-3.14,-2.58):
        box('trim',x,2.74,3.35,.28,.08,.64)
    # Rooftop sorting slot also marks the icon from near top-down views.
    box('slate',-3.14,1.13,4.48,1.7,1.7,.37,.11)
    for y in (.63,.96,1.29,1.62):
        box('frame',-3.14,y,4.703,1.36,.14,.09)
    box('glass',-3.14,-2.13,1.44,2.17,.087,1.63)
    box('slate',-3.14,-2.20,1.28,.087,.07,1.58)
    box('safety',-3.14,-2.42,2.38,2.50,.77,.18,.05)
    box('ivory',-3.14,-2.484,.32,2.22,.62,.24)
    for y in (-1.45,-.45,.55,1.55):
        box('glass',-4.47,y,1.52,.13,.74,1.45)
    # Index cabinets of three independent partitions, with colored headers.
    box('slate',1.31,2.46,2.01,6.16,.53,2.84)
    box('ivory',1.31,2.26,3.47,6.36,1.25,.18)
    box('ink',1.31,2.26,3.613,6.48,1.46,.14,.08)
    for x in (-1.71,.31,2.33,4.35):
        box('trim',x,1.78,1.95,.161,.93,2.69)
    # Route color continues up its archive, so lanes have a physical purpose.
    for lane,(x,color) in enumerate(((-.70,'safety'),(1.32,'aqua'),(3.34,'brick'))):
        box(color,x,1.48,3.19,1.855,.493,.351)
        box('ivory',x,1.232,3.19,.76,.069,.125)
        for level in range(3):
            z=1.27+level*.57
            box('frame',x,1.705,z-.24,1.859,.979,.093)
            for column in range(2):
                xx=x+(-.443 if column==0 else .443)
                mat='cream' if (level+column*2+lane)%3 else 'kraft'
                box(mat,xx,1.76,z+.037,.798,.787,.394)
                box('slate',xx,1.335,z+.07,.34,.075,.10)
        # Straight transport belts with rolled end caps and protective edges.
        box('slate',x,-.70,.594,1.39,3.97,.738)
        box('basalt',x,-.683,.985,1.26,3.927,.151)
        box(color,x,-2.661,.781,1.452,.186,.637)
        for sign in (-1,1):
            box('trim',x+sign*.67,-.695,1.058,.124,3.99,.141)
        for j in range(2):
            # Exposed, taped parcels neatly centered on the correct belt.
            y=(-1.96,-.34)[j]+lane*.39
            box('kraft',x,y,1.309,.823,.73,.492)
            box('trim',x+.061,y,1.577,.152,.733,.056)
        box('ink',x,-2.785,.824,.692,.085,.198)
    # Low return wall: narrow enough to leave the service entrance readable.
    box('cream',4.407,.64,.58,.203,3.13,.76)
    box('ivory',4.407,.64,1.013,.234,3.17,.129)


def emit():
    for material,(points,faces) in sorted(batches.items()):
        mesh = bpy.data.meshes.new(model+'_'+material)
        mesh.from_pydata(points, [], faces)
        mesh.update()
        obj = bpy.data.objects.new(model+'_'+material, mesh)
        bpy.context.scene.collection.objects.link(obj)
        mat = bpy.data.materials.new('KV '+material)
        col=(*palette[material],1)
        mat.diffuse_color = col
        mat.use_nodes = True
        shader = mat.node_tree.nodes.get('Principled BSDF')
        shader.inputs['Base Color'].default_value = col
        shader.inputs['Roughness'].default_value = .82
        mesh.materials.append(mat)
    bpy.context.view_layer.update()
    glb = out / (model+'.glb')
    bpy.ops.export_scene.gltf(filepath=str(glb), export_format='GLB', export_yup=True,
        export_texcoords=False, export_normals=True, export_animations=False,
        export_cameras=False, export_lights=False, export_materials='EXPORT')
    b=glb.read_bytes()
    magic,version,length,jslen,chunk=struct.unpack_from('<4s4I',b,0)
    assert magic==b'glTF' and version==2 and length==len(b) and chunk==0x4e4f534a
    f=json.loads(b[20:20+jslen])
    assert not f.get('extensionsRequired')
    assert all('uri' not in a for a in f['buffers'] + f.get('images',[]))
    prims=[p for mesh in f['meshes'] for p in mesh['primitives']]
    assert all(p.get('mode',4)==4 for p in prims)
    tris=sum(f['accessors'][p['indices']]['count']//3 for p in prims)
    coords=[f['accessors'][p['attributes']['POSITION']] for p in prims]
    lo=[min(acc['min'][i] for acc in coords) for i in range(3)]
    hi=[max(acc['max'][i] for acc in coords) for i in range(3)]
    assert abs(lo[1])<.001 and abs(hi[0]+lo[0])<.001 and abs(hi[2]+lo[2])<.001, (lo,hi)
    assert len(b)<200000 and tris<=2100, (len(b),tris)
    record=dict(id=model,file=glb.name,sheet='01 Buildings',bounds_m=[round(hi[i]-lo[i],3) for i in (0,2,1)],
        base_triangles=tris,pivot='bottom-center',exported_nodes=len(f['nodes']),bytes=len(b),exported_triangles=tris)
    print('VERIFIED',record)
    (out/(model+'.json')).write_text(json.dumps(record, indent=2)+'\n')

def render():
    sc=bpy.context.scene
    sc.render.engine='CYCLES'
    sc.cycles.samples=6
    sc.cycles.max_bounces=3
    sc.cycles.use_denoising=True
    sc.render.resolution_x=720
    sc.render.resolution_y=560
    sc.render.resolution_percentage=100
    sc.render.image_settings.file_format='JPEG'
    sc.render.image_settings.quality=91
    sc.view_settings.view_transform='Standard'
    target=Vector((0,0,1.65))
    def look(loc):
        return (target-Vector(loc)).to_track_quat('-Z','Y').to_euler()
    bpy.ops.object.camera_add(location=(9.6,-12.4,13.4))
    sc.camera=bpy.context.object
    sc.camera.rotation_euler=look((9.6,-12.4,15.05))
    sc.camera.location=(9.6,-12.4,15.05)
    sc.camera.data.type='ORTHO'
    sc.camera.data.ortho_scale=13.90 if model=="kafka" else 12.35
    sc.world=bpy.data.worlds.new('KV sky')
    sc.world.color=(.56,.61,.60)
    for power,position in [(2.15,(-5.2,-4.2,8.4)),(.61,(4.8,4.5,4.2))]:
        bpy.ops.object.light_add(type='SUN',location=position)
        light=bpy.context.object
        light.rotation_euler=look(position)
        light.data.energy=power
        light.data.angle=.19
    bpy.ops.mesh.primitive_plane_add(size=200,location=(0,0,-.002))
    mat=bpy.data.materials.new('Island')
    mat.diffuse_color=(.5,.56,.28,1)
    bpy.context.object.data.materials.append(mat)
    sc.render.filepath=str(out/(model+'.jpg'))
    bpy.ops.render.render(write_still=True)

if model=='redis': memory()
else: postal()
if "--render-only" not in args: emit()
if options.render: render()
