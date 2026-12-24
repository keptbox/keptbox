# KeptBox's marks in Dolphin (K1816, ADR 0046). Built by tools/dolphin.sh in a container.
cmake_minimum_required(VERSION 3.22)
project(keptboxoverlay LANGUAGES CXX)
find_package(ECM 6.0 REQUIRED NO_MODULE)
set(CMAKE_MODULE_PATH ${ECM_MODULE_PATH})
include(KDEInstallDirs)
include(KDECMakeSettings)
include(KDECompilerSettings NO_POLICY_SCOPE)
find_package(Qt6 REQUIRED COMPONENTS Core Network Widgets)
find_package(KF6 REQUIRED COMPONENTS KIO CoreAddons Service Purpose)

add_library(keptboxoverlay MODULE keptboxoverlay.cpp)
target_link_libraries(keptboxoverlay Qt6::Core Qt6::Network KF6::KIOWidgets)
set_target_properties(keptboxoverlay PROPERTIES PREFIX "")
install(TARGETS keptboxoverlay DESTINATION ${KDE_INSTALL_PLUGINDIR}/kf6/overlayicon)

add_library(keptboxactions MODULE keptboxactions.cpp)
target_link_libraries(keptboxactions Qt6::Core Qt6::Network Qt6::Widgets KF6::KIOWidgets KF6::CoreAddons)
set_target_properties(keptboxactions PROPERTIES PREFIX "")
install(TARGETS keptboxactions DESTINATION ${KDE_INSTALL_PLUGINDIR}/kf6/kfileitemaction)

add_library(keptboxshare MODULE keptboxshare.cpp)
target_link_libraries(keptboxshare Qt6::Core KF6::KIOGui KF6::Service KF6::CoreAddons KF6::Purpose)
set_target_properties(keptboxshare PROPERTIES PREFIX "")
install(TARGETS keptboxshare DESTINATION ${KDE_INSTALL_PLUGINDIR}/kf6/purpose)

# The probe loads the plugin as Dolphin does and prints what it marks: the Go test drives it.
add_executable(keptbox-probe probe.cpp)
target_link_libraries(keptbox-probe Qt6::Core Qt6::Widgets KF6::KIOWidgets KF6::CoreAddons)

add_executable(keptbox-share-probe shareprobe.cpp)
target_link_libraries(keptbox-share-probe Qt6::Widgets KF6::CoreAddons KF6::Purpose)
