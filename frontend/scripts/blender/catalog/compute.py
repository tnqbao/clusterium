"""Static compute/data architecture. PACK entries use the Clusterium box builder.

The same geometry is shared by a family; tint 'accent' and 'trim' as needed.
Local XY is ground. Facades face -Y and export looking toward glTF +Z.
All fixtures are opaque and static, including the timetable and clock.
"""

def _cd_colors(accent, trim):
    return dict(paving='919CA3', wall='D1D4CF', steel='303F4A',
                glass='79A3AE', accent=accent, trim=trim)


def _cd_slab(b, w, d):
    b(0, 0, 0, w, d, .20, 'paving', .15)


def _cd_showroom(b):
    # An empty threshold and raised merchandise plinths behind a deep awning.
    _cd_slab(b, 7.6, 5.8)
    b(0, .28, .20, 6.65, 4.23, .18, 'wall', .10)
    b(0, 1.47, .38, 6.41, 1.58, 2.37, 'wall', .09)
    b(0, 1.45, 2.75, 6.59, 1.85, .23, 'accent', .08)
    b(0, .65, .53, 5.89, .07, 1.91, 'glass')
    for x in (-3.10, 3.10):
        b(x, -.35, .38, .18, 2.12, 2.18, 'accent')
        b(x, -1.58, .38, .13, .13, 2.23, 'steel')
    for x in (-1.86, 0, 1.86):
        b(x, .10, .38, 1.35, 1, .30, 'steel', .07)
        b(x, .10, .68, 1.50, 1.06, .12, 'wall', .06)
        b(x, .13, .80, .16, .16, .33, 'trim')
        b(x, .13, 1.13, 1.14, .15, .74, 'steel', .04)
        b(x, .04, 1.21, 1.01, .04, .58, 'glass')
        b(x, .014, 1.60, .85, .018, .115, 'wall')
        b(x-.19, .014, 1.40, .47, .018, .07, 'accent')
    # Clerestory fascia spanning the storefront, leaving the displays visible.
    b(0, -1.63, 2.54, 6.80, .74, .21, 'accent', .07)
    b(0, -1.99, 2.54, 6.35, .045, .075, 'trim')
    for x in (-3.10, 3.10):
        b(x, -.45, 2.48, .21, 2.13, .15, 'steel')
    b(0, -2.02, .20, 3.20, .46, .09, 'wall', .06)
    for x in (-2.56, 2.56):
        b(x, -2.06, .20, .90, .45, .44, 'steel', .07)
        b(x, -2.07, .64, .82, .39, .08, 'accent', .05)


def _cd_workshop(b):
    # A deep repair bay with a stationary bench drill, tool wall and vents.
    _cd_slab(b, 8.2, 6)
    b(-1.97, .35, .20, 2.95, 4.26, 2.71, 'wall', .08)
    b(-1.97, .35, 2.91, 3.18, 4.46, .23, 'accent', .09)
    b(-2.08, -1.81, .25, 2.16, .13, 2.13, 'steel')
    for z in (.42, .75, 1.08, 1.41, 1.74, 2.07):
        b(-2.08, -1.89, z, 1.93, .05, .245, 'paving')
    for x, h in ((-2.49, 1.22), (-1.53, .69)):
        b(x, 1.39, 3.14, .51, .51, h, 'steel', .10)
        b(x, 1.39, 3.14+h-.14, .64, .64, .14, 'trim', .10)
    b(1.52, .28, .20, 4.06, 4.2, .12, 'steel')
    b(1.52, 2.20, .32, 4.06, .32, 2.38, 'wall')
    b(1.52, 1.78, 2.70, 4.20, 1.24, .17, 'accent', .045)
    b(1.43, 2.01, 1.09, 3.56, .09, 1.06, 'steel')
    for i, x in enumerate((.07, .63, 1.19, 1.75, 2.31, 2.87)):
        b(x, 1.94, 1.32, .14, .07, .56, 'trim' if i%2 else 'glass')
        b(x, 1.94, 1.81, .32, .07, .12, 'wall')
    b(1.46, 1.54, .32, 3.54, .65, .70, 'accent')
    b(1.46, 1.51, 1.02, 3.70, .80, .12, 'wall')
    b(1.35, -.45, .32, 1.30, 1.31, .54, 'accent', .06)
    b(1.35, -.45, .86, 1.44, 1.4, .12, 'paving')
    b(.95, -.03, .98, .32, .31, 1.22, 'steel')
    b(1.16, -.31, 2.10, .86, 1, .35, 'trim', .065)
    b(1.30, -.55, 1.59, .24, .24, .51, 'steel', .065)
    b(1.35, -.55, .98, .74, .52, .21, 'glass', .04)
    for x in (.04, 2.85):
        b(x, -.44, .32, .06, 2.29, .018, 'trim')


def _cd_scheduler(b):
    # The clock tower and large printed timetable read from the street.
    _cd_slab(b, 7.5, 5.6)
    b(.77, .40, .2, 4.79, 3.36, 2.42, 'wall', .10)
    b(.77, .40, 2.62, 4.97, 3.57, .19, 'accent', .085)
    b(.77, .62, 2.81, 3.9, 2.66, .15, 'paving', .05)
    b(-2.26, -.05, .2, 1.87, 2.73, 4.08, 'accent', .095)
    b(-2.26, -.05, 4.28, 2.04, 2.9, .18, 'steel', .075)
    b(-2.26, -.05, 4.46, 1.87, 2.68, .23, 'wall', .09)
    b(-2.26, -1.44, .24, 1.12, .12, 1.94, 'steel')
    b(-2.26, -1.52, .35, .91, .05, 1.60, 'glass')
    b(-2.26, -1.50, 2.59, 1.57, .18, 1.45, 'steel', .035)
    b(-2.26, -1.61, 2.69, 1.32, .055, 1.25, 'wall')
    b(-2.26, -1.65, 3.26, .095, .04, .53, 'steel')
    b(-2.08, -1.65, 3.26, .46, .04, .10, 'steel')
    b(.85, -1.31, .7, 3.87, .11, 1.57, 'steel')
    b(.85, -1.39, 2, 3.65, .062, .12, 'trim')
    for i in range(4):
        z=.88+.29*i
        for x,w in ((-.60,.39), (.38,.85+.14*(i%3)), (2.04,.57)):
            b(x, -1.38, z, w, .04, .09, 'glass' if i%2 else 'wall')
    for y in (-.54, .37, 1.28):
        b(3.18, y, 1.2, .08, .70, .87, 'glass')
    for x in (-.03, 1.83):
        b(x, -1.94, .2, 1.20, .53, .52, 'accent')
        b(x, -1.94, .72, 1.28, .65, .09, 'wall')
        b(x, -1.87, .81, .53, .14, .28, 'steel')


def _cd_workflow(b):
    # A shared, still conveyor passes through three distinct processing cells.
    _cd_slab(b, 9, 6)
    for i, x in enumerate((-2.61, 0, 2.61)):
        top = 2.57 + i * .53
        b(x, 1.32, .20, 2.47, 2.20, top-.20, 'wall', .08)
        b(x, 1.32, top, 2.62, 2.39, .22, 'accent', .09)
        b(x, 1.54, top+.22, 1.85, .95, .23, 'steel', .06)
        b(x, .20, top-.83, 2.13, .09, .50, 'glass')
        for dx in (-.68, .68):
            b(x+dx, -.53, .20, .20, 1.35, 1.93, 'steel')
        b(x, -.57, 2.13, 1.67, 1.43, .25, 'trim', .06)
        b(x, -.68, 1.56, .53, .59, .57, 'accent')
        b(x, -1.70, 1, 1.12, .66, .28+i*.12, 'wall', .04)
        for dx in (-.39, .39):
            b(x+dx, -1.7, 1.28+i*.12, .085, .63, .047, 'accent')
        b(x, -1.64, .20, 1.48, .75, .61, 'steel')
    b(0, -1.68, .81, 8.10, 1.06, .19, 'paving', .04)
    for y in (-2.16, -1.20):
        b(0, y, 1, 8.05, .076, .12, 'steel')
    for x in (-3.58, -1.70, -1.26, -.81, .88, 1.31, 1.76, 3.56):
        b(x, -1.68, 1, .10, .77, .053, 'trim')

def _cd_inference(b):
    # Four finned compute cabinets beneath a processor-shaped cooling crown.
    _cd_slab(b, 7.9, 6.2)
    b(-1.63, .14, .20, 3.24, 4.62, 2.95, 'wall', .20)
    b(-1.63, .14, 3.15, 3.44, 4.79, .20, 'steel', .18)
    b(-1.63, .14, 3.35, 3.20, 4.52, .15, 'accent', .14)
    b(-1.63, .45, 3.50, 2.31, 2.31, .27, 'steel', .11)
    b(-1.63, .45, 3.77, 1.71, 1.71, .21, 'trim', .10)
    b(-1.63, .45, 3.98, 1.21, 1.21, .08, 'accent', .08)
    for t in (-.76, -.26, .26, .76):
        for side in (-1, 1):
            b(-1.63+t, .45+side*1.28, 3.52, .15, .28, .11, 'wall')
            b(-1.63+side*1.28, .45+t, 3.52, .28, .15, .11, 'wall')
    b(-1.64, -2.2, .68, 2.76, .10, 1.82, 'glass')
    b(-1.64, -2.31, 2.46, 2.84, .43, .114, 'accent')
    for x in (-2.16,-1.10):
        b(x, -2.274, .65, .07, .07, 1.82, 'steel')
    b(1.63, .13, .20, 3.28, 4.62, .18, 'steel', .11)
    b(1.63, 2.28, .38, 3.28, .28, 2.64, 'wall')
    b(1.63, 2.08, 3.02, 3.46, .81, .19, 'accent', .08)
    for x in (.87, 2.44):
        for y in (-1.12,.81):
            b(x,y,.38,1.06,1.23,1.99,'steel',.072)
            b(x,y,2.37,1.04,1.19,.13,'accent',.065)
            for dx in (-.26,0,.26):
                b(x+dx,y,2.50,.12,.97,.044,'paving')
            for z in (.76,1.21,1.66,2.11):
                b(x,y-.62,z,.82,.05,.10,'glass')


def _cd_express(b):
    # Rapid retrieval: three banks of individual cubbies under one cantilever.
    _cd_slab(b, 8.5, 5.75)
    b(0, .63, .20, 7.03, 3.27, .28, 'steel', .085)
    b(0, .94, .48, 6.72, 2.55, 2.08, 'wall', .13)
    b(0, .83, 2.56, 7.01, 2.97, .23, 'accent', .09)
    for i, x in enumerate((-2.12, 0, 2.12)):
        b(x, -.35, .54, 1.94, .11, 1.86, 'steel')
        for row in range(3):
            for col in (-1,1):
                b(x+col*.45, -.54, .65+row*.545, .84, .31, .45,
                  'trim' if (i+row+col)%3==0 else 'paving')
        b(x, -.85, .47, 1.9, .64, .12, 'wall')
        b(x, -1.26, .2, 1.34, .33, .15, 'accent', .05)
        b(x, -1.63, .2, 1.34, .33, .07, 'wall')
    for k in range(3):
        # Offset slats read as fast lanes; no simulated traffic is attached.
        b(-2.17+.62*k, .88, 2.79, .40, 1.94, .16, 'wall', .07)
    b(2.09, .99, 2.79, 1.80, 1.58, .41, 'steel', .06)
    for x in (1.54,1.81,2.08,2.35,2.62):
        b(x, .99, 3.2, .16, 1.25, .08, 'paving')
    b(3.385,.87,.64,.07,1.88,1.63,'steel')
    b(3.436,.87,1.62,.052,1.63,.47,'glass')
    for x in (-3.28,3.28):
        b(x,-1.48,.20,.13,.13,2.40,'steel')
    b(0,-1.23,2.56,7.07,1.27,.19,'accent',.10)
    b(0,-1.83,2.56,6.63,.09,.089,'trim')


def _cd_library(b):
    # A stepped portal and three open book stacks with individual end tabs.
    _cd_slab(b, 9.2, 7)
    b(0,.29,.20,7.90,5.13,.25,'wall',.08)
    b(0,2.48,.45,7.84,.62,2.76,'wall')
    b(0,2.48,3.21,8.09,.91,.23,'accent',.065)
    b(-2.80,.43,.45,2.22,4.25,2.91,'accent',.095)
    b(-2.80,.43,3.36,2.39,4.42,.20,'steel',.085)
    b(-2.80,.43,3.56,2.20,4.20,.245,'wall',.08)
    b(-2.80,-1.72,.45,1.50,.09,2.21,'steel')
    b(-2.80,-1.78,.52,1.30,.06,1.99,'glass')
    for i,x in enumerate((-.79, .91, 2.61)):
        b(x,.58,.45,.91,2.92,1.98,'steel')
        for z in (.57,1.17,1.77):
            b(x,-.91,z,.76,.13,.42,'trim')
            b(x+.12,-.99,z,.10,.045,.42,'accent')
            for k in range(4):
                b(x+.48,-.45+k*.65,z,.09,.55,.42,
                  'trim' if (k+i)%2 else 'paving')
        b(x,.58,2.43,1.04,3.03,.15,'accent',.04)
        b(x,1.49,2.58,.81,.54,.09,'wall')
        b(x,-1.71,.45,.68,.46,.72,'paving',.035)
        b(x,-1.71,1.17,.77,.55,.11,'steel')
        b(x,-1.59,1.28,.69,.14,.42,'steel')
        b(x,-1.676,1.34,.58,.04,.29,'glass')
    for y,z in ((-2.49,.20),(-2.18,.28)):
        b(-2.8,y,z,1.99,.46,.08,'wall')


def _cd_warehouse(b):
    # A product-independent warehouse: recessed docks, storage stacks and a roof monitor.
    _cd_slab(b,9,5.48)
    b(0,.32,.20,8.01,4.16,.33,'steel',.07)
    b(-2.10,.45,.53,3.67,3.83,2.80,'wall',.08)
    b(-2.10,.45,3.33,3.87,4.03,.21,'accent',.08)
    b(-2.10,.79,3.54,2.54,1.54,.42,'steel',.07)
    b(-2.10,.79,3.96,2.70,1.67,.18,'accent',.075)
    b(-2.10,.004,3.63,2.21,.05,.23,'glass')
    for x in (-2.93,-1.25):
        b(x,-1.49,.54,1.38,.11,2.01,'steel')
        for z in (.68,1.08,1.48,1.88):
            b(x,-1.565,z,1.22,.078,.34,'paving')
        b(x,-1.71,2.53,1.54,.59,.17,'trim')
        b(x,-1.87,.20,1.47,.54,.27,'paving')
    b(1.87,2.14,.53,4.26,.33,2.62,'wall')
    b(1.87,1.91,3.15,4.36,.93,.24,'accent',.06)
    for x in (.68,2.85):
        for y in (-.51,.93):
            b(x,y,.53,1.17,1.29,.135,'trim')
            for z in (.665,1.475,2.285):
                b(x,y,z,1.07,1.19,.77,'paving')
                b(x,y,z+.77,1.11,1.22,.04,'accent')
                b(x,y-.608,z+.40,.49,.035,.17,'wall')
        b(x,1.77,.53,.095,.16,2.62,'steel')


PACK = [
    ('web-showroom', _cd_colors('547FA8','D7AC68'), _cd_showroom),
    ('worker-workshop', _cd_colors('547FA8','CA944F'), _cd_workshop),
    ('scheduler-dispatch', _cd_colors('547FA8','E1BA72'), _cd_scheduler),
    ('workflow-factory', _cd_colors('547FA8','D29C5D'), _cd_workflow),
    ('inference-lab', _cd_colors('547FA8','86C2C2'), _cd_inference),
    ('cache-express', _cd_colors('57917D','CEBC91'), _cd_express),
    ('search-library', _cd_colors('57917D','C9AA78'), _cd_library),
    ('database-generic', _cd_colors('57917D','CCAB77'), _cd_warehouse),
]
