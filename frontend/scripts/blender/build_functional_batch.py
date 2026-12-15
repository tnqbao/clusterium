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

def railway(b):
    b(0,0,0,9.35,6,.22,'base',.16)
    # Two parallel tracks: distinct ordered partitions; the rolling stock is parked.
    for y in [-1.97,-.43]:
        b(0,y,.22,8.61,1.24,.051,'stone',.11)
        for x in [-3.96,-3.19,-2.42,-1.65,-.88,-.11,.66,1.43,2.20,2.97,3.74]:
            b(x,y,.27,.16,1.09,.076,'dark')
        for rail in [y-.36,y+.36]:
            b(0,rail,.346,8.50,.064,.085,'steel')
        b(-4.04,y,.43,.16,1.01,.30,'amber',.03)
    for x,y,color in [(-1.86,-1.97,'amber'),(1.26,-.43,'steel')]:
        b(x,y,.48,2.04,.74,.17,'dark',.05)
        b(x,y,.63,1.93,.81,.75,color,.075)
        b(x,y,1.38,1.82,.73,.084,'steel',.055)
        for dx in [-.68,.68]:
            b(x+dx,y,.422,.28,.82,.245,'dark',.05)
        for dx in [-.59,-.2,.19,.58]:
            b(x+dx,y-.405,.70,.055,.020,.56,'dark')
    # Rear sorting shed and an overhead partition dispatch gantry.
    b(-1.27,1.71,.22,5.93,1.77,.30,'stone',.065)
    b(-1.27,1.71,.52,5.80,1.59,2.23,'dark',.065)
    b(-1.27,1.71,2.75,6.07,1.83,.18,'steel',.085)
    b(-1.27,1.71,2.93,5.76,1.57,.31,'base',.08)
    for x in [-3.18,-1.85,-.52,.81]:
        b(x,.90,.73,1.12,.068,1.36,'steel',.04)
        b(x,.855,1.78,.95,.018,.45,'glass')
        b(x,1.09,3.24,.11,1.14,.08,'steel')
    for y in [-2.52,.32]:
        b(3.32,y,.22,.32,.33,3.25,'dark',.04)
        b(3.32,y,.22,.55,.53,.21,'stone',.055)
    b(3.32,-1.10,3.47,.72,3.34,.32,'steel',.06)
    b(3.32,-1.10,3.79,.57,3.23,.21,'dark',.06)
    b(3.32,-1.10,4.0,.65,3.14,.16,'amber',.06)
    b(3.32,-.99,4.16,.42,1.16,.588,'dark',.075)

def proxy(b):
    b(0,0,0,8.6,6.6,.22,'base',.17)
    # Split-level rear switching hall and front sheltered handoff lanes.
    b(0,1.19,.22,5.91,2.82,.17,'dark',.08)
    b(0,1.19,.39,5.76,2.68,2.63,'stone',.11)
    b(0,1.37,3.02,6.11,2.79,.19,'dark',.085)
    b(0,1.37,3.21,6.03,2.71,.19,'blue',.10)
    b(.56,1.55,3.40,2.58,1.04,.30,'dark',.10)
    b(.56,1.55,3.70,2.40,.92,.12,'blue',.06)
    b(0,-.22,1.93,5.49,.085,.46,'glass',.035)
    for x in [-2.45,-1.63,-.81,0,.81,1.63,2.45]:
        b(x,-.274,1.93,.052,.023,.46,'dark')
    for x in [-1.70,0,1.70]:
        b(x,-1.38,.22,1.28,3.35,.06,'dark')
        b(x,-.23,.28,1.14,.082,1.48,'dark',.042)
        b(x,-.281,1.34,.76,.020,.18,'glass')
        for y in [-2.70,-2.03,-1.36,-.69]:
            b(x,y,.282,.055,.36,.021,'mark')
    for x in [-2.64,2.64]:
        b(x,-2.43,.28,.19,.23,2.24,'dark',.024)
        b(x,-2.43,.22,.36,.44,.16,'stone',.04)
    b(0,-1.53,2.51,5.76,2.06,.22,'blue',.10)
    b(0,-2.54,2.53,5.57,.040,.13,'mark')
    for x in [-1.70,0,1.70]:
        b(x,-2.552,2.38,.60,.09,.125,'dark',.025)
        b(x,-2.606,2.40,.48,.015,.044,'glass')
    for y in [.64,1.34,2.04]:
        b(2.91,y,.83,.063,.41,.96,'dark',.025)
        b(2.955,y,1.06,.038,.27,.46,'blue',.022)

PACK=[
    ('kafka',{'base':'929294','stone':'B3AD9E','dark':'303136','steel':'55575F','amber':'C89454','glass':'6D8B97'},railway),
    ('reverse-proxy-transit',{'base':'898D98','stone':'C6CCD3','dark':'34414F','blue':'648FAD','glass':'75ABB7','mark':'D4BE80'},proxy),
]
for name,palette,build in PACK:
    scene,cams=model(name,palette,build)
    try:
        for i,cam in enumerate(cams):
            scene.camera=cam
            scene.render.filepath=str(out/(name+'-'+str(i)+'.png'))
            bpy.ops.render.render(write_still=True)
    finally:
        scene.camera=cams[0]
