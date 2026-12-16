# Check which PlatformIO environment is currently building
if(DEFINED PIOENV)
    set(CURRENT_ENV "${PIOENV}")
elseif(DEFINED ENV{PIOENV})
    set(CURRENT_ENV "$ENV{PIOENV}")
elseif(DEFINED SDKCONFIG AND SDKCONFIG MATCHES "sdkconfig\\.([^/\\\\]+)$")
    set(CURRENT_ENV "${CMAKE_MATCH_1}")
else()
    set(CURRENT_ENV "control-node") # Fallback value if built outside PlatformIO
endif()

# Apply source file filtering based on the active environment
if(CURRENT_ENV STREQUAL "control-node")
    # Equivalent to: +<control-node/> -<base-station/>
    idf_component_register(
        SRC_DIRS "control-node"
        INCLUDE_DIRS "control-node"
    )
elseif(CURRENT_ENV STREQUAL "as5600-test")
    idf_component_register(
        SRC_DIRS "as5600-test"
        INCLUDE_DIRS "as5600-test" "control-node"
    )
else()
    # Equivalent to: +<base-station/> -<control-node/>
    idf_component_register(
        SRC_DIRS "base-station"
        INCLUDE_DIRS "base-station"
    )
endif()
