"""Platform campus + neutral fallback. Feed PACK into the Clusterium box exporter."""
PL_COLORS = dict(base='9298A3', wall='D6D7D7', frame='343F50', tint='89839F',
                 glass='7097A8', trim='B7B0CF')


def pl_slab(b, w=8.2, d=6.2):
    b(0,0,0,w,d,.18,'base',.15)


def pl_hall(b,x,y,w,d,h,finish='tint'):
    b(x,y,.18,w,d,.16,'frame',.07)
    b(x,y,.34,w-.12,d-.12,h-.50,'wall',.09)
    b(x,y,h-.16,w+.18,d+.18,.16,finish,.10)


def pl_registry(b):
    # Deep rear stack with a front-face inventory of shipping layers.
    pl_slab(b)
    pl_hall(b,-.78,.99,5.32,3.32,3.45)
    b(-.78,.96,3.45,4.77,2.64,.20,'frame',.13)
    b(-.78,.96,3.65,4.58,2.44,.12,'trim',.09)
    b(-.78,-.66,.34,4.85,.15,2.74,'frame')
    for i,x in enumerate((-2.34,-.78,.78)):
        for j in range(3):
            z=.47+.83*j
            b(x,-.95,z,1.38,.62,.67,('glass','tint','trim')[(i+j)%3],.04)
            b(x-.37,-1.28,z+.40,.42,.055,.13,'wall')
        b(x,-1.65,.18,1.40,.64,.29,'wall')
    # A separate loading dock with stacked wrapped layers.
    b(2.78,-.16,.18,1.48,3.57,.24,'frame',.08)
    for j in range(5):
        b(2.78,.67,.42+j*.44,1.33,1.63,.44,'trim' if j%2 else 'tint',.06)
    b(2.78,.67,2.62,.15,1.60,.05,'frame')
    b(2.78,-.16,1.52,.15,.06,2.18,'frame')
    b(2.78,-1.07,.42,1.22,1.15,.67,'glass',.05)
    b(2.78,-1.675,.73,.38,.06,.16,'wall')


def pl_config(b):
    # Three-tier civic office. Large fixed slider reliefs indicate settings.
    pl_slab(b,7.4,5.9)
    for floor in range(3):
        z=.18+1.15*floor
        w=5.9-.82*floor
        y=.25+.24*floor
        d=3.80-.48*floor
        b(0,y,z,w,d,1.01,'wall',.09)
        b(0,y,z+1.01,w+.16,d+.16,.14,'tint',.06)
        b(0,y-d/2-.01,z+.29,w-.40,.07,.49,'glass')
        b(w/2,y,z+.29,.065,d-.43,.49,'glass')
        for x in (-1.02,0,1.02):
            b(x,y-d/2-.06,z+.29,.065,.055,.49,'frame')
    b(.04,-1.73,.18,1.26,.12,.99,'frame')
    b(.04,-1.81,.18,.98,.09,.85,'glass')
    b(.04,-1.89,1.11,1.66,.54,.15,'trim',.055)
    b(.04,-2.11,.18,1.90,.69,.11,'wall',.04)
    b(0,.71,3.63,3.20,2.11,.11,'frame',.075)
    for y,x in ((.17,-.75),(.71,.72),(1.25,-.23)):
        b(0,y,3.74,2.33,.115,.085,'trim')
        b(x,y,3.79,.35,.34,.17,'wall',.07)


def pl_ci(b):
    # Three modular assembly booths connected by an exposed bench.
    pl_slab(b,8.6,6.3)
    for i,x in enumerate((-2.48,0,2.48)):
        h=(2.46,3.23,4.00)[i]
        pl_hall(b,x,1.02,2.16,3.11,h)
        b(x,-.54,.35,1.71,.14,h-1.14,'frame')
        b(x,-.635,h-1.25,1.35,.10,.27,'glass')
        b(x,.72,h,1.82,.74,.22,'frame',.06)
        b(x,.72,h+.22,1.61,.60,.09,'trim',.04)
    b(0,-1.58,.73,7.24,1.13,.19,'frame',.055)
    for x in (-3.36,-1.28,1.28,3.36):
        b(x,-1.58,.18,.18,.96,.55,'frame')
    for i in range(19):
        b(-3.33+.37*i,-1.58,.92,.20,1.01,.065,'base')
    for i,x in enumerate((-2.48,0,2.48)):
        for j in range(i+1):
            b(x,-1.58,.985+j*.25,1.02-.08*j,.81,.25,('glass','trim','tint')[j],.03)


def pl_cd(b):
    # Elevated deployment control room spanning three release platforms.
    pl_slab(b)
    pl_hall(b,0,1.35,6.43,2.49,1.94,'frame')
    for x in (-2.17,0,2.17):
        b(x,.10,.27,1.75,.19,1.36,'frame')
        b(x,-.22,1.50,1.79,.79,.15,'trim',.04)
        b(x,-1.25,.18,1.65,2.54,.09,'frame',.04)
        # Stylized outbound arrows, not active traffic.
        b(x,-1.42,.27,.22,.86,.04,'wall')
        for j in range(3):
            b(x,-1.90-.13*j,.27,.89-.32*j,.13,.04,'wall')
        b(x,-.62,.27,.97,.67,.43,'tint',.07)
    b(0,1.24,1.94,3.38,2.16,1.04,'wall',.12)
    b(0,.16,2.17,3.11,.08,.58,'glass')
    b(1.69,1.26,2.17,.075,1.73,.58,'glass')
    b(0,1.16,2.98,3.66,2.47,.18,'frame',.08)
    # Low split fin emphasizes the outbound fan silhouette.
    b(0,1.16,3.16,1.57,1.50,.29,'tint',.08)
    for x in (-.48,0,.48):
        b(x,.96,3.45,.22,.79,.11,'trim',.045)


def pl_scale(b):
    # Graduated modular annexes and a fixed dispatch gantry with a plus cut-in.
    pl_slab(b)
    for i,x in enumerate((-2.42,0,2.42)):
        for j in range(i+1):
            z=.18+1.18*j
            b(x,.72,z,2.11,3.15,.99,'wall',.07)
            b(x,-.86,z+.23,1.76,.054,.55,'glass')
            b(x+1.065,.72,z+.23,.065,2.37,.55,'glass')
            b(x,.72,z+.99,2.24,3.24,.19,'tint',.045)
        b(x,-1.84,.18,1.63,1.28,.13,'frame',.05)
        b(x,-1.84,.31,.80,.18,.04,'trim')
    b(-2.42,-1.84,.31,.18,.80,.04,'trim')
    b(2.42,.72,3.72,1.65,1.65,.12,'frame',.09)
    b(2.42,.72,3.84,.34,1.14,.14,'trim')
    b(2.42,.72,3.84,1.14,.34,.14,'trim')


def pl_policy(b):
    # Regulatory hall with portico on a stepped plinth and a balanced roof relief.
    pl_slab(b,7.8,6.25)
    b(0,-1.90,.18,5.66,1.74,.14,'wall',.05)
    b(0,-1.72,.32,5.38,1.41,.15,'base',.04)
    b(0,-1.53,.47,5.14,1.05,.16,'wall',.04)
    b(0,.77,.18,5.64,3.26,2.56,'wall',.09)
    b(0,-.87,.63,4.91,.11,1.97,'frame')
    b(0,-.95,.63,1.53,.10,1.77,'glass')
    for x in (-2.34,-1.21,1.21,2.34):
        b(x,-1.56,.63,.49,.49,.22,'tint',.04)
        b(x,-1.56,.85,.29,.29,1.70,'wall',.06)
        b(x,-1.56,2.55,.49,.49,.19,'tint',.04)
    b(0,.10,2.74,5.88,4.80,.22,'frame',.075)
    b(0,.10,2.96,5.64,4.57,.27,'tint',.09)
    b(0,.36,3.23,.24,2.38,.12,'wall')
    b(0,.36,3.23,3.59,.23,.12,'wall')
    for x in (-1.69,1.69):
        b(x,.36,3.35,.82,1.09,.12,'trim',.17)


def pl_operator(b):
    # Open maintenance pit with a bridge hoist, spare parts and a service bay.
    pl_slab(b,8.25,6.05)
    pl_hall(b,-2.12,.39,2.87,4.08,2.88)
    b(-2.12,-1.65,.38,2.22,.14,1.92,'frame')
    for j in range(6):
        b(-2.12,-1.75,.56+j*.245,1.91,.07,.16,'base')
    b(-2.12,-1.78,2.32,2.45,.59,.16,'trim',.05)
    b(-2.12,.49,2.88,1.82,2.13,.21,'frame',.08)
    for y in (-.18,.27,.72,1.17):
        b(-2.12,y,3.09,1.48,.20,.06,'glass')
    b(1.52,-.18,.18,2.87,4.43,.09,'frame',.08)
    for x in (.31,2.73):
        b(x,-.18,.27,.28,4.18,.11,'trim',.03)
        b(x,.38,.38,.21,.31,2.34,'tint',.045)
        b(x,.38,2.72,.37,2.20,.16,'frame',.025)
    b(1.52,.38,2.88,2.94,.44,.24,'tint',.05)
    b(1.52,.38,2.45,.50,.53,.44,'frame',.065)
    b(1.52,.38,1.78,.09,.09,.67,'base')
    b(1.52,.38,1.68,.41,.15,.10,'trim')
    b(1.52,.21,.27,1.54,1.97,.32,'base',.08)
    for x in (1.03,1.52,2.01):
        b(x,.21,.59,.32,1.51,.44,'glass',.04)


def pl_neutral(b):
    # No logo, helipad, signal, traffic or product-specific color.
    pl_slab(b,6.8,5.6)
    pl_hall(b,0,.31,4.42,3.48,2.42)
    b(0,.31,2.42,4.08,3.13,.10,'base',.06)
    b(0,-1.44,.34,.94,.13,1.49,'frame')
    b(0,-1.52,.34,.75,.045,1.35,'base')
    for x in (-1.32,1.32):
        b(x,-1.43,1.00,1.03,.09,.74,'frame')
        b(x,-1.49,1.08,.87,.05,.58,'glass')
    for y in (-.47,.48,1.43):
        b(2.18,y,1,.105,.65,.74,'glass')


PACK=[
    ('registry-warehouse',PL_COLORS,pl_registry),
    ('configuration-office',PL_COLORS,pl_config),
    ('ci-assembly-plant',PL_COLORS,pl_ci),
    ('cd-deployment-center',PL_COLORS,pl_cd),
    ('autoscaler-dispatch',PL_COLORS,pl_scale),
    ('policy-office',PL_COLORS,pl_policy),
    ('operator-workshop',PL_COLORS,pl_operator),
    ('generic-building',dict(base='9298A3',wall='C5CAD0',frame='59616B',tint='9CA3AF',glass='858F99'),pl_neutral),
]
