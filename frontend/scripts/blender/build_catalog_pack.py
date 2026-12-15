"""Build the first architectural assets for the functional catalog. Set PACK_OUT."""
import os
from pathlib import Path
import bpy
from mathutils import Vector

out=Path(os.environ['PACK_OUT'])
out.mkdir(parents=True,exist_ok=True)

def model(name, palette, build):
    scene=bpy.data.scenes.new('Clusterium '+name)
    bpy.context.window.scene=scene
    coll=bpy.data.collections.new(name+' export')
    scene.collection.children.link(coll)
    vs,fs,ms=[],[],[]
    keys=list(palette)
    def mat(key,color):
        def linear(t):
            return t/12.92 if t<=.04045 else ((t+.055)/1.055)**2.4
        c=tuple(linear(int(color[i:i+2],16)/255) for i in (0,2,4))+(1,)
        m=bpy.data.materials.new(name+' '+key)
        m.diffuse_color=c
        m.use_nodes=True
        n=next(n for n in m.node_tree.nodes if n.type=='BSDF_PRINCIPLED')
        n.inputs['Base Color'].default_value=c
        n.inputs['Roughness'].default_value=.84
        return m
    def box(x,y,z,w,d,h,style,ch=0):
        a,b,c,e=x-w/2,x+w/2,y-d/2,y+d/2
        p=[(a,c),(b,c),(b,e),(a,e)] if not ch else [
            (a+ch,c),(b-ch,c),(b,c+ch),(b,e-ch),(b-ch,e),(a+ch,e),(a,e-ch),(a,c+ch)]
        o,n=len(vs),len(p)
        vs.extend((u,v,t) for t in (z,z+h) for u,v in p)
        fs.extend([tuple(o+i for i in reversed(range(n))),tuple(o+n+i for i in range(n))])
        fs.extend((o+i,o+(i+1)%n,o+n+(i+1)%n,o+n+i) for i in range(n))
        ms.extend([keys.index(style)]*(n+2))
    build(box)
    mesh=bpy.data.meshes.new(name)
    mesh.from_pydata(vs,[],fs)
    mesh.update()
    for k,v in palette.items():
        mesh.materials.append(mat(k,v))
    for p,i in zip(mesh.polygons,ms):
        p.material_index=i
    obj=bpy.data.objects.new(name,mesh)
    coll.objects.link(obj)
    bpy.ops.export_scene.gltf(filepath=str(out/(name+'.glb')),export_format='GLB',collection=coll.name,use_active_scene=True,export_animations=False)
    def point(o,target):
        o.rotation_euler=(Vector(target)-o.location).to_track_quat('-Z','Y').to_euler()
    cams=[]
    for i,xyz in enumerate([(9,-13,14),(-10,11,9)]):
        c=bpy.data.cameras.new(name+' camera '+str(i))
        c.type='ORTHO'
        c.ortho_scale=12.8
        o=bpy.data.objects.new(c.name,c)
        scene.collection.objects.link(o)
        o.location=xyz
        point(o,(0,0,1.56))
        cams.append(o)
    for key,xyz,power in [('Key',(1,-6,10),2100),('Rim',(4,5,9),1450),('Fill',(-6,-3,7),800)]:
        light=bpy.data.lights.new(key,'AREA')
        light.energy=power
        light.size=7
        o=bpy.data.objects.new(key,light)
        scene.collection.objects.link(o)
        o.location=xyz
        point(o,(0,0,1))
    bpy.ops.mesh.primitive_plane_add(size=120,location=(0,0,-.035))
    bpy.context.object.data.materials.append(mat('preview','B6B9BF'))
    scene.world=bpy.data.worlds.new(name+' world')
    scene.world.use_nodes=True
    next(n for n in scene.world.node_tree.nodes if n.type=='BACKGROUND').inputs['Strength'].default_value=.32
    scene.render.engine='CYCLES'
    scene.cycles.samples=12
    scene.cycles.use_denoising=True
    scene.render.resolution_x=650
    scene.render.resolution_y=650
    scene.render.resolution_percentage=100
    scene.render.image_settings.file_format='PNG'
    scene.camera=cams[0]
    bpy.data.libraries.write(str(out/(name+'.blend')),{scene},fake_user=True,compress=True)
    return scene,cams

# Keep generation scoped; previews are opt-in so batches can publish promptly.
root = Path(__file__).resolve().parent
groups = os.environ.get("PACK_GROUPS", "compute,network,ops,platform").split(",")
render = set(filter(None, os.environ.get("PACK_RENDER", "").split(",")))
for key in groups:
    if key not in {"compute", "network", "ops", "platform"}:
        raise ValueError(f"unknown pack: {key}")
    spec = root / "catalog" / (key + ".py")
    scope = {"__name__": "__catalog_pack__"}
    exec(compile(spec.read_text(), str(spec), "exec"), scope)
    for name, palette, build in scope["PACK"]:
        scene, cams = model(name, palette, build)
        for i, cam in enumerate(cams) if name in render else []:
            scene.camera = cam
            scene.render.filepath = str(out / (name + "-" + str(i) + ".png"))
            bpy.ops.render.render(write_still=True)
        scene.camera = cams[0]
