# A port of one local header, so that installing downloads nothing.
file(INSTALL "${CURRENT_PORT_DIR}/greeting.h" DESTINATION "${CURRENT_PACKAGES_DIR}/include")
file(WRITE "${CURRENT_PACKAGES_DIR}/share/${PORT}/copyright" "Public domain\n")
