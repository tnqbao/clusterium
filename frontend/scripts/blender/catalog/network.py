"""Static, box-batched low-poly service landmarks. Local +Z up, -Y toward the street."""

_STORAGE = dict(base="93969B", stone="D0CBBC", dark="384751", accent="B69A70", glass="748E94", mark="E5D8AB")
_MESSAGE = dict(base="959798", stone="D3CEC1", dark="354451", accent="D49A50", glass="728F9C", mark="F0E7CD")
_NETWORK = dict(base="9098A2", stone="C2C9CC", dark="314554", accent="648FAD", glass="78A9B1", mark="E3D5A0")


def _pad(b, width, depth):
    b(0, 0, 0, width, depth, .20, "base", .18)


def _block_modules(b):
    # Three retrievable units per tier. Equal modules, stepped yard, two bus rails.
    _pad(b, 7.6, 5.9)
    b(0, .22, .20, 6.78, 4.46, .23, "dark", .12)
    for row, y in enumerate((-.89, 1.25)):
        for x in (-2.12, 0, 2.12):
            for level in range(1 + row):
                z = .43 + level * 1.45
                b(x, y, z, 1.99, 1.97, 1.45, "stone", .11)
                b(x, y - .989, z + .16, 1.61, .095, 1.12, "dark")
                b(x, y - 1.052, z + .26, 1.45, .060, .91, "accent")
                b(x, y - 1.092, z + .57, .58, .038, .15, "mark")
            b(x, y, 1.88 + 1.45 * row, 1.64, 1.66, .09, "accent", .085)
            b(x, y, 1.97 + 1.45 * row, .93, .87, .07, "glass")
    for x in (-3.34, 3.34):
        b(x, .14, .43, .10, 4.25, .22, "accent")
        b(x, .14, .65, .08, 4.23, .07, "mark")


def _file_archive(b):
    # Receding records hall; stepped tabs indexed by a transverse card catalogue.
    _pad(b, 8.2, 5.95)
    b(0, 1.55, .20, 6.85, 1.92, 2.98, "stone", .11)
    b(0, 1.55, 3.18, 7.02, 2.04, .16, "dark", .12)
    b(0, 1.55, 3.34, 6.74, 1.81, .18, "accent", .11)
    for x in (-2.55, -.85, .85, 2.55):
        b(x, .566, 2.39, 1.46, .068, .50, "glass")
        b(x, .515, 2.35, 1.50, .12, .065, "dark")
    for i, x in enumerate((-2.46, -.82, .82, 2.46)):
        b(x, -.77, .20, 1.23, 2.67, 1.70, "dark", .05)
        for level in range(3):
            z = .31 + .50 * level
            b(x, -2.144, z, 1.08, .105, .428, "stone")
            b(x, -2.21, z + .17, .48, .051, .11, "accent")
        for j in range(3):
            y = -1.72 + j * .86
            b(x, y, 1.90, 1.14, .77, .085, "accent")
            b(x + (-.25 if (i+j)%2 else .25), y + .25, 1.985, .47, .19, .16, "mark")


def _backup_bunker(b):
    # Reinforced, stepped concrete shell with twin replica hatches and recessed door.
    _pad(b, 8.6, 6.3)
    for z, w, d, h, c in ((.20, 7.69, 4.88, .62, "dark"),
                           (.82, 7.25, 4.49, 1.08, "stone"),
                           (1.9, 6.62, 4.06, .51, "base"),
                           (2.41, 5.94, 3.52, .24, "stone")):
        b(0, .28, z, w, d, h, c, .67)
    for x in (-1.23, 1.23):
        b(x, .27, 2.65, 1.84, 1.82, .13, "dark", .40)
        b(x, .27, 2.78, 1.53, 1.52, .12, "accent", .32)
        for off in (-.24, .24):
            b(x + off, .27, 2.9, .095, .75, .07, "dark")
        b(x, .27, 2.97, .72, .109, .07, "base")
    b(0, -2.04, .2, 3.53, .91, 2.19, "dark", .17)
    b(0, -2.04, 2.39, 3.73, 1.03, .17, "stone", .12)
    for x in (-.62, .62):
        b(x, -2.512, .32, 1.16, .09, 1.72, "base")
        b(x, -2.57, 1.42, .71, .056, .20, "glass")
        b(x, -2.57, .94, 1.01, .061, .13, "accent")
    for x in (-2.49, 2.49):
        b(x, -2.02, .82, .48, .42, 1.24, "base", .053)
        b(x, -2.08, 2.06, .44, .30, .10, "mark")


def _broker_sorter(b):
    # Existing message-broker footprint. A single receiving deck feeds three bays.
    _pad(b, 10, 6.2)
    b(0, 1.81, .20, 8.52, 1.84, 2.10, "stone", .125)
    b(0, 1.81, 2.30, 8.69, 2.01, .13, "dark", .095)
    b(0, 1.81, 2.43, 8.46, 1.8, .17, "accent", .095)
    for x in (-2.65, 0, 2.65):
        b(x, .85, .39, 1.72, .13, 1.54, "dark")
        b(x, .775, 1.51, 1.46, .041, .28, "glass")
        b(x, -.66, .20, 1.15, 3.00, .30, "base")
        b(x, -.66, .50, 1.03, 3.00, .08, "dark")
        for off in (-.533, .533):
            b(x + off, -.66, .58, .086, 2.97, .14, "accent")
        for y in (-1.91, -1.47, -1.03, -.59, -.15, .29, .73):
            b(x, y, .58, .96, .11, .07, "base")
        for off in (-.64, .64):
            b(x + off, -.92, .20, .10, .16, 1.24, "dark")
        b(x, -.92, 1.44, 1.42, .24, .20, "accent")
        b(x, -.92, 1.64, .48, .21, .07, "mark")
    b(0, -2.31, .20, 7.58, .30, .33, "dark", .05)
    b(0, -2.31, .53, 7.56, .28, .095, "accent")
    for x, y in ((-2.65, -.32), (0, -1.48), (2.65, .25)):
        b(x, y, .65, .71, .64, .49, "stone", .034)
        b(x, y, 1.14, .16, .62, .023, "mark")


def _post_office(b):
    # Street-side letterboxes, private PO boxes, stepped envelope frieze.
    _pad(b, 7.6, 5.76)
    b(0, .49, .20, 6.41, 3.47, .22, "dark", .10)
    b(0, .49, .42, 6.24, 3.27, 2.18, "stone", .09)
    b(0, .49, 2.60, 6.52, 3.59, .16, "dark", .09)
    b(0, .49, 2.76, 6.10, 3.11, .33, "accent", .23)
    b(0, -.14, 3.09, 2.58, .35, 1.27, "dark", .043)
    b(0, -.334, 3.20, 2.31, .05, .99, "mark")
    for i in range(5):
        for sign in (-1, 1):
            b(sign * (1.006 - i * .221), -.372, 4.022 - i * .135, .268, .031, .158, "accent")
    b(-1.44, -1.18, .61, 2.52, .12, 1.48, "dark")
    for x in (-2.38, -1.75, -1.12, -.49):
        for z in (.72, 1.16, 1.60):
            b(x, -1.254, z, .53, .063, .367, "accent")
            b(x, -1.299, z+.175, .29, .041, .066, "mark")
    b(1.48, -1.18, .42, 1.59, .13, 1.88, "dark")
    b(1.48, -1.258, .46, 1.36, .06, 1.71, "glass")
    b(1.48, -1.47, 2.25, 2.14, .89, .15, "accent", .08)
    b(1.48, -1.52, .2, 2.04, .74, .22, "stone", .05)
    for x in (-2.31, -1.44):
        b(x, -2.15, .2, .53, .52, 1.04, "accent", .069)
        b(x, -2.15, 1.24, .60, .58, .15, "dark", .08)
        b(x, -2.416, .972, .39, .038, .096, "dark")


def _main_gateway(b):
    # A through-building: two separate inspection aisles, a shared upper gatehouse.
    _pad(b, 8.74, 5.84)
    for s in (-1, 1):
        x = s * 1.241
        b(x, 0, .20, 1.93, 5.5, .075, "dark")
        for off in (-.78, .78):
            b(x+off, 0, .275, .045, 5.28, .025, "mark")
        b(s*3.00, 0, .20, 1.54, 2.94, 3.95, "stone", .15)
        b(s*3.00, 0, 4.15, 1.62, 3.05, .21, "accent", .125)
        for y in (-1.50, 1.50):
            b(s*3.00, y, .70, 1.04, .084, 2.89, "dark")
            b(s*3.00, y*1.04, .86, .77, .06, 2.58, "glass")
        b(s*3.786, 0, 1.78, .068, 2.48, .81, "accent")
        b(s*3.825, 0, 1.95, .031, 2.12, .50, "glass")
        b(x, -1.14, 2.45, 1.36, .13, .205, "dark")
        b(x, -1.224, 2.49, .76, .062, .091, "mark")
    b(0, 0, .2, .55, 3.84, .20, "stone", .115)
    b(0, -.14, .40, .49, 1.67, 1.76, "accent", .058)
    b(0, -.14, 1.34, .52, 1.72, .52, "glass", .043)
    b(0, -.14, 2.16, .64, 1.86, .115, "dark")
    b(0, 0, 2.65, 4.62, 2.43, .19, "dark")
    b(0, 0, 2.84, 4.56, 2.33, .79, "accent")
    b(0, 0, 3.63, 4.61, 2.41, .21, "stone", .067)
    for x in (-1.64, -.55, .55, 1.64):
        b(x, -1.18, 2.997, .971, .067, .48, "glass")


def _junction(b):
    # One arrival apron, three independent exit channels; no synthetic moving cars.
    _pad(b, 9, 7)
    b(0, -2.3975, .20, 1.87, 1.905, .09, "dark")
    b(0, -.32, .20, 7.66, 2.25, .09, "dark", .37)
    for x in (-2.82, 0, 2.82):
        b(x, 2.07, .20, 1.86, 2.55, .09, "dark")
        for off in (-.791, .791):
            b(x+off, 2.07, .29, .053, 2.36, .022, "mark")
        for y in (1.25, 1.99, 2.73):
            b(x, y, .29, .053, .411, .023, "stone")
    for x in (-1.41, 1.41):
        b(x, 1.93, .20, .89, 2.59, .21, "stone", .22)
        b(x, 1.57, .41, .37, .42, 1.23, "dark", .04)
    b(0, 1.57, 1.64, 7.11, .55, .24, "accent", .071)
    for x in (-2.82, 0, 2.82):
        b(x, 1.57, 1.88, 1.22, .21, .39, "dark")
        b(x, 1.445, 1.96, .86, .052, .225, "mark")
    for x in (-.79, .79):
        b(x, -2.395, .29, .053, 1.79, .024, "mark")
    # Compact traffic-control kiosk faces the fan-out.
    b(-2.63, -2.41, .2, 1.59, 1.31, .34, "stone", .169)
    b(-2.63, -2.41, .54, 1.25, 1.04, 1.43, "accent", .117)
    b(-2.63, -2.41, 1.97, 1.59, 1.31, .18, "dark", .108)
    b(-2.63, -2.41, 2.15, 1.46, 1.22, .74, "glass", .095)
    b(-2.63, -2.41, 2.89, 1.73, 1.51, .26, "accent", .14)
    for x in (1.48, 2.31, 3.14):
        b(x, -1.95, .20, .57, .24, .34, "stone", .057)


def _directory_office(b):
    # Tiered card-index sign above a row of registration desks.
    _pad(b, 7.83, 5.63)
    b(-1.82, .46, .2, 2.59, 3.81, 3.52, "stone", .122)
    b(-1.82, .46, 3.72, 2.74, 3.93, .19, "accent", .099)
    for z in (.73, 1.57, 2.41):
        b(-1.82, -1.465, z, 1.98, .096, .65, "dark")
        b(-1.82, -1.533, z+.09, 1.84, .071, .47, "accent")
        b(-1.82, -1.58, z+.231, .63, .046, .16, "mark")
    b(1.35, 1.11, .2, 3.75, 2.18, 2.51, "stone", .075)
    b(1.35, 1.11, 2.71, 3.86, 2.36, .16, "dark", .077)
    b(1.35, 1.11, 2.87, 3.62, 2.12, .18, "accent", .118)
    for i in range(3):
        x = .14 + i*1.18
        b(x, -.012, 1.10, .91, .106, 1.14, "glass")
        b(x, -.49, .20, 1.04, .74, .92, "accent", .061)
        b(x, -.49, 1.12, 1.13, .84, .114, "stone", .043)
        b(x, -.29, 1.234, .51, .09, .32, "dark")
        b(x, -.352, 1.28, .39, .034, .19, "glass")
        b(x, -.298, 2.27, 1.15, .73, .132, "accent")
        b(x, -.64, 2.402, .38, .09, .21, "mark")
    for y in (.56, 1.54):
        b(3.24, y, 1.0, .065, .61, 1.15, "glass")


def _mesh_exchange(b):
    # Four endpoint kiosks and their local sidecar cabinets, tied to one raised hub.
    _pad(b, 8.35, 6.42)
    b(0, 0, .20, 2.32, 2.19, 2.22, "dark", .39)
    b(0, 0, 2.42, 3.07, 2.94, .21, "stone", .61)
    b(0, 0, 2.63, 2.87, 2.72, .87, "glass", .57)
    b(0, 0, 3.50, 3.13, 2.97, .26, "accent", .61)
    b(0, 0, 3.76, 2.01, 1.84, .19, "dark", .406)
    b(0, 0, 3.95, 1.48, 1.31, .13, "stone", .281)
    for x in (-2.85, 2.85):
        b(x, 0, .20, .54, 2.39, .219, "accent")
        b(x*.6, 0, .20, 1.94, .56, .219, "accent")
        for y in (-1.79, 1.79):
            b(x, y, .20, 1.57, 1.48, 1.16, "stone", .139)
            b(x, y, 1.36, 1.60, 1.51, .37, "glass", .129)
            b(x, y, 1.73, 1.71, 1.64, .194, "accent", .169)
            b(x, y, 1.924, .77, .73, .13, "dark", .10)
            b(x*.64, y, .20, .49, .89, .91, "dark", .055)
            b(x*.64, y, 1.11, .51, .90, .16, "mark", .039)
    for y in (-1.79, 1.79):
        b(0, y, .20, 3.2, .32, .13, "base")
        b(0, y, .33, 3.2, .16, .078, "accent")


def _cni_station(b):
    # Utility exchange. Broad cable trenches and their matching physical plug banks.
    _pad(b, 8.41, 5.98)
    b(0, 1.35, .20, 7.38, 2.09, .35, "dark", .13)
    for x in (-2.34, 0, 2.34):
        b(x, 1.35, .55, 2.09, 1.83, 1.84, "stone", .099)
        b(x, 1.35, 2.39, 2.19, 1.93, .23, "accent", .11)
        b(x, 1.35, 2.62, 1.68, 1.34, .10, "dark", .053)
        for y in (.87, 1.19, 1.51, 1.83):
            b(x, y, 2.72, 1.53, .141, .11, "base")
        b(x, .413, .87, 1.72, .096, 1.16, "dark")
        b(x, .348, 1.57, 1.39, .054, .27, "glass")
        b(x, -1.09, .20, 1.48, 2.81, .136, "dark", .064)
        for i in (-1, 0, 1):
            xx = x + i*.42
            b(xx, -.952, .336, .237, 2.37, .177, "accent")
            b(xx, .20, .502, .237, .211, .716, "accent")
            b(xx, .262, 1.02, .32, .23, .29, "mark", .035)
        b(x, -2.056, .336, 1.52, .48, .53, "stone", .066)
        b(x, -2.056, .866, 1.32, .42, .105, "accent")
    for x in (-3.62, 3.62):
        b(x, -.18, .2, .19, .22, 1.05, "base", .053)
        b(x, -.18, 1.25, .23, .26, .21, "mark", .04)


def _tunnel_station(b):
    # A cut-through stepped embankment. Two actual open bores with concrete portals.
    _pad(b, 8.96, 6.34)
    for x in (-1.43, 1.43):
        b(x, 0, .20, 2.22, 5.84, .08, "dark")
        for off in (-.953, .953):
            b(x+off, 0, .28, .07, 5.66, .026, "mark")
    for x, w in [(-3.10, 1.1), (0, .64), (3.10, 1.1)]:
        b(x, 0, .20, w, 4.31, 2.07, "dark")
        for y in (-2.19, 2.19):
            b(x, y, .20, w+.13, .16, 2.18, "stone")
    for x in (-3.891, 3.891):
        b(x, 0, .20, .484, 3.78, 1.13, "base", .072)
        b(x, 0, 1.33, .48, 3.71, .17, "stone", .078)
    for x in (-2.467, -.402, .402, 2.467):
        b(x, 0, 1.92, .32, 4.28, .37, "dark")
        for y in (-2.19, 2.19):
            b(x, y, 1.94, .37, .16, .45, "stone")
    b(0, 0, 2.27, 7.30, 4.33, .52, "base", .08)
    for y in (-2.20, 2.20):
        b(0, y, 2.38, 7.39, .19, .34, "stone")
    for x in (-1.43, 1.43):
        b(x, -2.321, 2.40, 1.18, .101, .27, "accent")
        b(x, -2.387, 2.48, .69, .06, .09, "mark")
    b(0, 0, 2.79, 6.53, 3.71, .43, "stone", .37)
    b(0, 0, 3.22, 5.85, 3.22, .29, "accent", .35)
    for x in (-1.42, 1.42):
        b(x, .24, 3.51, 1.39, 1.80, .14, "dark", .079)
        for i in (-.57, 0, .57):
            b(x, .24+i, 3.65, 1.22, .245, .106, "glass")


PACK = [
    ("block-storage-modules", _STORAGE, _block_modules),
    ("file-storage-archive", _STORAGE, _file_archive),
    ("backup-bunker", _STORAGE, _backup_bunker),
    ("message-broker", _MESSAGE, _broker_sorter),
    ("mail-post-office", _MESSAGE, _post_office),
    ("api-gateway", _NETWORK, _main_gateway),
    ("external-lb-terminal", _NETWORK, _junction),
    ("discovery-office", _NETWORK, _directory_office),
    ("mesh-control-hub", _NETWORK, _mesh_exchange),
    ("cni-infrastructure", _NETWORK, _cni_station),
    ("tunnel-station", _NETWORK, _tunnel_station),
]
