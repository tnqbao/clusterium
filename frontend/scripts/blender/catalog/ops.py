"""Static security and observability landmarks for the Clusterium pack.

Each builder takes the shared exporter's box(x,y,z,w,d,h,style,ch=0).
The same six opaque material keys are used throughout. No live indicators.
"""

_OPS_BASE = dict(base='929BA2', stone='CFD4D5', steel='303E4D', glass='69939D')
_SEC = dict(_OPS_BASE, accent='936B78', trim='CAB284')
_OBS = dict(_OPS_BASE, accent='4B9B9B', trim='B0D6D0')


def _ops_pad(b, width=7.60, depth=5.60):
    b(0, 0, 0, width, depth, .18, 'base', .14)


def _ops_badge(b, x, y, z):
    """An inset ID card with abstract portrait and two engraved lines."""
    b(x, y, z, 1.24, .10, .88, 'steel', .035)
    b(x, y-.057, z+.084, 1.07, .024, .71, 'stone')
    b(x-.29, y-.079, z+.44, .20, .024, .22, 'accent')
    b(x-.29, y-.079, z+.21, .36, .024, .19, 'accent')
    for offset, width in [(.49,.44),(.33,.31)]:
        b(x+.08+width*.25, y-.079, z+offset, width, .024, .06, 'steel')


def _ops_checkpoint(b):
    _ops_pad(b)
    # Verification office with a high pass-card plaque. Two distinct turnstiles.
    b(-2.16, .29, .18, 2.15, 3.53, .21, 'steel', .085)
    b(-2.16, .29, .39, 2.05, 3.43, 2.33, 'stone', .08)
    b(-2.16, .29, 2.72, 2.29, 3.68, .22, 'accent', .09)
    b(-2.16, -1.437, .64, 1.55, .066, .77, 'glass')
    b(-2.16, -1.535, .56, 1.75, .29, .11, 'steel')
    _ops_badge(b, -2.16, -1.465, 1.62)
    for x in [-.88, 1.08, 3.04]:
        b(x, -.03, .18, .20, .44, 2.19, 'steel', .035)
        b(x, -.03, .18, .44, .66, .25, 'stone', .055)
        b(x, -1.09, .18, .42, .67, .82, 'steel', .052)
        b(x, -1.09, 1, .42, .67, .11, 'trim', .05)
        b(x, -1.23, 1.11, .22, .20, .032, 'glass')
    b(1.08, -.03, 2.37, 4.52, 1.44, .21, 'accent', .075)
    for x in [.10, 2.06]:
        b(x, -1.09, .18, 1.50, 2.75, .024, 'stone')
        b(x-.14, -1.09, .78, 1.35, .078, .09, 'steel')
        b(x, -.765, 2.09, .83, .067, .31, 'steel')
        b(x, -.805, 2.21, .42, .024, .068, 'trim')


def _ops_vault(b):
    _ops_pad(b, 7.30, 5.70)
    # Nested massive shells, armored door, central wheel and steel hinges.
    b(0, .24, .18, 6.22, 4.20, .32, 'steel', .36)
    b(0, .24, .5, 5.99, 3.95, 2.66, 'base', .39)
    b(0, .24, 3.16, 6.13, 4.08, .29, 'steel', .39)
    b(0, .24, 3.45, 5.63, 3.54, .18, 'accent', .35)
    b(0, .24, 3.63, 3.20, 2.05, .13, 'steel', .31)
    for x in [-2.30, 2.30]:
        b(x, -1.76, .5, .38, .34, 2.66, 'stone', .065)
    for y in [-.84, .24, 1.32]:
        for x in [-2.995, 2.995]:
            b(x, y, .50, .26, .36, 2.66, 'steel', .045)
    b(0, -1.83, .31, 3.24, .48, 2.69, 'steel', .10)
    b(0, -2.115, .53, 2.79, .16, 2.26, 'stone', .055)
    b(0, -2.255, .67, 2.49, .15, 1.98, 'base', .05)
    for z in [.87, 2.13]:
        b(-1.33, -2.285, z, .36, .26, .37, 'steel', .055)
        b(1.28, -2.29, z, .44, .19, .19, 'steel')
    b(0, -2.36, 1.55, 1.32, .14, .18, 'steel')
    b(0, -2.36, 1.03, .18, .14, 1.22, 'steel')
    b(0, -2.455, 1.43, .43, .13, .43, 'trim', .05)


def _ops_certification(b):
    _ops_pad(b)
    # Registry wing and a raised civic portico carrying an embossed seal.
    b(0, .64, .18, 6.27, 3.03, 2.21, 'stone', .1)
    b(0, .64, 2.39, 6.50, 3.21, .19, 'accent', .077)
    for x in [-2.19, 2.19]:
        for dx in [-.33,.33]:
            b(x+dx, -.895, .83, .46, .052, 1.24, 'glass')
        b(x, -.98, .70, 1.43, .28, .13, 'steel')
    for i in range(3):
        b(0, -1.41, .18+i*.11, 3.2-i*.21, 2.15-i*.34, .11, 'stone', .044)
    b(0, -.91, .51, 1.28, .14, 1.70, 'steel', .056)
    b(0, -.99, .58, 1.06, .05, 1.47, 'glass')
    b(0, -1.027, .58, .061, .035, 1.47, 'steel')
    for x in [-1.05, 1.05]:
        b(x, -1.69, .51, .32, .32, 2.00, 'stone', .055)
        b(x, -1.69, .51, .44, .44, .20, 'steel', .048)
    b(0, -1.29, 2.43, 2.97, 1.65, .22, 'steel', .065)
    b(0, -.71, 2.65, 2.18, 2.19, 1.34, 'accent', .11)
    b(0, -.71, 3.99, 2.29, 2.28, .14, 'stone', .06)
    b(0, -1.834, 2.79, .96, .085, 1.09, 'stone')
    for z in [3.43, 3.59]:
        b(-.055, -1.887, z, .635, .035, .06, 'steel')
    b(.19, -1.92, 2.98, .30, .10, .31, 'trim', .045)
    for x in [.11,.27]:
        b(x, -1.918, 2.71, .085, .065, .28, 'trim')


def _ops_inspection(b):
    _ops_pad(b, 8.44, 5.51)
    # Open transverse inspection belt; separate intake and output trays.
    b(-1.62, 1.29, .18, 3.65, 1.72, 2.18, 'stone', .11)
    b(-1.62, 1.29, 2.36, 3.84, 1.86, .19, 'steel', .082)
    b(-1.62, .4, 1.15, 3.12, .092, .86, 'glass')
    for x in [-3.19,-1.34,.85,3.17]:
        b(x, -1.07, .18, .25, 1.19, .61, 'steel')
    b(0, -1.07, .79, 7.55, 1.42, .24, 'base', .065)
    for x in [-3.36,-2.88,-2.40,-1.92,-1.44,1.55,2.03,2.51,2.99,3.47]:
        b(x, -1.07, 1.03, .23, 1.26, .085, 'steel')
    for y in [-1.99,-.15]:
        b(.14, y, .18, 1.95, .39, 2.51, 'accent', .042)
        b(.14, y, .18, 2.07, .45, .32, 'steel', .046)
        b(.14, y, 1.26, 1.53, .45, .99, 'stone', .05)
    b(.14, -1.07, 2.69, 2.10, 2.33, .44, 'accent', .08)
    b(.14, -1.07, 3.13, 1.20, 1.64, .19, 'steel', .065)
    for x in [-.69,.97]:
        b(x, -1.07, 2.54, .12, 1.54, .15, 'glass')
    for x in [-2.16,2.76]:
        b(x, -1.07, 1.115, .93, .75, .64, 'trim', .054)
        b(x, -1.07, 1.755, .135, .75, .024, 'stone')


def _ops_watchtower(b):
    _ops_pad(b, 6.17, 5.32)
    b(0, .06, .18, 3.22, 3.14, .39, 'steel', .34)
    b(0, .06, .57, 1.96, 1.93, 2.51, 'stone', .27)
    b(0, -.924, .57, .81, .10, 1.32, 'steel')
    for z in [1.95,2.51]:
        b(0, .06, z, 2.05, 2.01, .15, 'accent', .26)
    b(0, .06, 3.08, 4.18, 3.85, .28, 'steel', .73)
    b(0, .06, 3.36, 3.35, 3.06, .35, 'accent', .57)
    b(0, .06, 3.71, 3.29, 3.00, .90, 'glass', .54)
    b(0, .06, 4.61, 3.99, 3.73, .20, 'steel', .64)
    b(0, .06, 4.81, 3.10, 2.87, .26, 'accent', .51)
    for x in [-.99,0,.99]:
        for y in [-1.44,1.56]:
            b(x, y, 3.71, .09, .071, .9, 'steel')
    for x in [-1.65,1.65]:
        for y in [-.75,.73]:
            b(x, y, 3.71, .065, .098, .9, 'steel')
    for i in range(3):
        b(0, -1.89+.26*i, .18, 1.31, .26, .13*(i+1), 'stone')
def _ops_monitor(b):
    _ops_pad(b, 7.67, 5.44)
    # Instrument hall, three rooftop sampling cylinders and a calibrated ruler.
    b(-.74, .18, .18, 4.88, 3.72, .27, 'steel', .16)
    b(-.74, .18, .45, 4.73, 3.56, 1.98, 'stone', .11)
    b(-.74, .18, 2.43, 4.96, 3.80, .22, 'accent', .17)
    b(-.74, -1.63, 1.03, 4.26, .12, .98, 'steel')
    b(-.74, -1.7, 1.15, 4.02, .042, .74, 'glass')
    for x in [-2.12, -.74, .64]:
        b(x, -.04, 2.65, .96, .96, .28, 'steel', .28)
        b(x, -.04, 2.93, .78, .78, .50, 'base', .22)
        b(x, -.04, 3.43, .84, .84, .10, 'trim', .24)
        b(x, -1.74, 1.15, .069, .051, .74, 'steel')
    b(2.44, .10, .18, 1.52, 2.01, .35, 'steel', .14)
    b(2.44, .10, .53, 1.06, 1.52, 3.71, 'accent', .11)
    b(2.44, .10, 4.24, 1.23, 1.72, .22, 'steel', .078)
    b(2.44, -.693, 1.04, .76, .07, 2.80, 'steel')
    for i in range(9):
        width=.55 if i%2==0 else .30
        b(2.16+width/2, -.738, 1.22+i*.29, width, .029, .071, 'trim')


def _ops_records(b):
    _ops_pad(b)
    # An archive cutaway: a row of deep records cabinets with recessed pulls.
    b(0, .11, .18, 6.50, 4.10, .27, 'steel', .11)
    b(0, 1.49, .45, 6.44, 1.25, 2.64, 'stone', .074)
    b(0, 1.49, 3.09, 6.58, 1.49, .22, 'accent', .081)
    for x in [-2.48,-1.24,0,1.24,2.48]:
        b(x, .27, .45, 1.15, 1.47, 2.43, 'steel', .044)
        b(x, .27, 2.88, 1.15, 1.47, .095, 'base', .044)
        for i in range(3):
            z=.54+.75*i
            b(x, -.51, z, 1.01, .111, .635, 'stone')
            b(x, -.59, z+.32, .48, .097, .12, 'accent', .029)
    b(1.02, -1.46, .45, 2.46, .63, .65, 'accent', .046)
    b(1.02, -1.46, 1.1, 2.56, .69, .11, 'steel', .046)
    for x in [.33,.83,1.33]:
        b(x, -1.46, 1.21, .42, .45, .36, 'trim', .023)


def _ops_tracking(b):
    _ops_pad(b, 8.34, 5.57)
    # A recessed bent transfer path through four survey gates.
    b(-1.67, -1.34, .18, 3.83, 1.06, .12, 'steel', .062)
    b(.15, -.26, .18, 1.06, 2.05, .12, 'steel')
    b(1.66, 1.29, .18, 3.95, 1.06, .12, 'steel', .063)
    b(-1.85, -1.34, .30, 3.33, .18, .031, 'trim')
    b(.15, -.03, .30, .18, 2.79, .031, 'trim')
    b(1.95, 1.29, .30, 3.30, .18, .031, 'trim')
    for x,y in [(-2.94,-1.34),(-1.29,-1.34),(1.27,1.29),(2.94,1.29)]:
        for dy in [-.71,.71]:
            b(x, y+dy, .18, .30, .29, 1.92, 'accent', .032)
            b(x, y+dy, .18, .43, .35, .25, 'base', .036)
        b(x, y, 2.10, .40, 1.84, .22, 'steel', .05)
        b(x, y, 2.32, .32, .68, .11, 'trim')
    b(-2.20, 1.15, .18, 2.64, 1.99, 2.77, 'stone', .12)
    b(-2.20, 1.15, 2.95, 2.90, 2.23, .22, 'accent', .11)
    b(-2.20, .125, 1.55, 2.35, .084, .82, 'glass')
    b(-.86, 1.15, 1.55, .082, 1.68, .82, 'glass')
    b(2.36, -1.32, .18, 2.08, 1.30, .76, 'stone', .065)
    b(2.36, -1.32, .94, 2.18, 1.37, .11, 'accent', .07)


def _ops_dashboard(b):
    _ops_pad(b, 8.25, 5.84)
    # Cutaway control room with blank wall displays, operator rows and aisles.
    b(0, .03, .18, 7.22, 4.91, .26, 'steel', .13)
    b(0, 1.94, .44, 7.05, .75, 3.36, 'stone', .105)
    b(0, 1.9, 3.8, 7.33, 1.10, .25, 'accent', .095)
    for x in [-2.21,0,2.21]:
        b(x, 1.47, 1.21, 2.11, .24, 2.11, 'steel', .038)
        b(x, 1.33, 1.39, 1.87, .05, 1.77, 'glass')
        b(x, 1.302, 2.24, 1.86, .018, .053, 'base')
        b(x, 1.302, 1.40, .056, .018, 1.75, 'base')
    for x in [-3.37,3.37]:
        b(x, .13, .44, .32, 3.12, 1.00, 'stone', .05)
        b(x, .13, 1.44, .36, 3.2, .15, 'accent', .05)
    for x in [-1.32,1.32]:
        for y in [-1.34,.07]:
            b(x, y, .44, 2.13, .53, .67, 'base', .05)
            b(x, y, 1.11, 2.24, .66, .105, 'trim', .052)
            b(x, y+.16, 1.215, 1.00, .08, .42, 'steel')
            b(x, y-.59, .44, .59, .45, .57, 'accent', .067)


def _ops_emergency(b):
    _ops_pad(b)
    # Two equipment bays with a compact static alarm bell on the corner.
    b(-.77, .33, .18, 4.94, 3.69, 2.53, 'stone', .105)
    b(-.77, .33, 2.71, 5.15, 3.97, .21, 'accent', .09)
    for x in [-1.91,.36]:
        b(x, -1.55, .18, 1.93, .15, 2.10, 'steel')
        b(x, -1.65, .23, 1.65, .077, 1.88, 'base')
        for z in [.49,.94,1.39,1.84]:
            b(x, -1.70, z, 1.61, .04, .065, 'stone')
        b(x, -2.07, .18, 1.94, .83, .033, 'steel')
    b(2.35, .47, .18, 1.95, 3.04, 3.19, 'steel', .18)
    b(2.35, -.89, 2.02, 1.70, .52, .78, 'glass', .12)
    b(2.35, .47, 3.37, 2.14, 3.25, .22, 'accent', .17)
    b(2.35, -.13, 3.59, 1.41, 1.41, .19, 'trim', .40)
    b(2.35, -.13, 3.78, 1.07, 1.07, .55, 'base', .31)
    b(2.35, -.13, 4.33, .75, .75, .19, 'steel', .22)
    for x in [1.59,3.11]:
        b(x, -.13, 3.59, .12, .19, 1.12, 'steel')
    b(2.35, -.13, 4.71, 1.76, .21, .13, 'steel', .04)


def _ops_collect(b):
    _ops_pad(b, 7.86, 5.86)
    # Three side conduits converge into a common header before export.
    b(0, 1.57, .18, 6.61, 1.73, 1.82, 'stone', .12)
    b(0, 1.57, 2.0, 6.79, 1.86, .21, 'accent', .10)
    b(0, .9, .18, 2.10, 2.93, 2.99, 'steel', .215)
    b(0, .90, 3.17, 2.29, 3.04, .22, 'accent', .19)
    b(0, .91, 3.39, 1.08, 1.33, .46, 'base', .14)
    b(0, -.62, 1.63, 1.65, .14, .84, 'glass')
    b(0, -.76, .47, 5.75, .45, .49, 'steel', .12)
    for x in [-2.46,0,2.46]:
        b(x, -1.66, .18, .98, 1.76, .29, 'base', .095)
        b(x, -1.46, .47, .54, 1.55, .49, 'accent', .10)
        b(x, -1.69, .47, .68, .17, .57, 'trim', .04)
        b(x, -2.26, .18, 1.04, .59, 1.15, 'steel', .075)
        b(x, -2.26, 1.33, .88, .47, .14, 'accent', .08)
    for x in [-2.12,2.12]:
        b(x, .68, 1.04, 1.6, .105, .68, 'glass')


PACK = [
    ('identity-checkpoint', _SEC, _ops_checkpoint),
    ('secure-vault', _SEC, _ops_vault),
    ('certification-office', _SEC, _ops_certification),
    ('inspection-station', _SEC, _ops_inspection),
    ('runtime-watchtower', _SEC, _ops_watchtower),
    ('monitoring-station', _OBS, _ops_monitor),
    ('records-center', _OBS, _ops_records),
    ('tracking-center', _OBS, _ops_tracking),
    ('dashboard-command-center', _OBS, _ops_dashboard),
    ('emergency-station', _OBS, _ops_emergency),
    ('telemetry-collection', _OBS, _ops_collect),
]
