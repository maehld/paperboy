# Keep the ESP-IDF build independent of the Python component manager: the
# firmware only uses ESP-IDF components and the vendored MIT components under
# components/, so there are no managed dependencies to resolve.
import os
os.environ["IDF_COMPONENT_MANAGER"] = "0"
