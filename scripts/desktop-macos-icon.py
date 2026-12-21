"""Frame the shared artwork for macOS 14 and 15. macOS 26 remasks this tile."""
from xml.etree import ElementTree as ET

svg = "http://www.w3.org/2000/svg"
ET.register_namespace("", svg)
icon = ET.parse("mygo/assets/ratash.svg").getroot()
defs = icon.find(f"{{{svg}}}defs")
shape = defs.find(".//*[@id='ratashsquircle']")
# Continuous corners on a 100-unit tile, with straight sides between corners.
shape.set("d", (
    "M31 0H69 C79 0 83.5 0 89.5 3.2 C92.7 4.9 95.1 7.3 96.8 10.5 C100 16.5 100 21 100 31"
    "V69 C100 79 100 83.5 96.8 89.5 C95.1 92.7 92.7 95.1 89.5 96.8 C84 100 79 100 69 100"
    "H31 C21 100 16.5 100 10.5 96.8 C7.3 95.1 4.9 92.7 3.2 89.5 C0 83.5 0 79 0 69"
    "V31 C0 21 0 16.5 3.2 10.5 C4.9 7.3 7.3 4.9 10.5 3.2 C16 0 21 0 31 0Z"
))
# A centered 824 px tile leaves 100 px per side for the shadow.
icon.set("viewBox", "0 0 1024 1024")
art = icon.find(f"{{{svg}}}g")
icon.remove(art)
tile = ET.SubElement(icon, "g", transform="translate(100 100) scale(8.24)")
blur = ET.SubElement(defs, "filter", id="shadow", x="-15%", y="-15%", width="130%", height="130%")
ET.SubElement(blur, "feGaussianBlur", stdDeviation="2.4")
ET.SubElement(tile, "use", href="#ratashsquircle", y="1.2", opacity=".25", filter="url(#shadow)")
tile.append(art)
print(ET.tostring(icon, encoding="unicode"))
