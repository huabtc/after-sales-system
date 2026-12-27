cmake_minimum_required(VERSION 3.22)
project(aftersales-station LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_AUTOMOC ON)
if(NOT CMAKE_BUILD_TYPE)
  set(CMAKE_BUILD_TYPE Release)
endif()

find_package(Qt6 6.4 REQUIRED COMPONENTS Widgets Network Multimedia Concurrent Test)
find_package(ZXing 2.1 REQUIRED)

add_library(station STATIC
  src/camera.cpp src/checkpage.cpp src/config.cpp src/label.cpp src/printer.cpp
  src/reader.cpp src/server.cpp src/sound.cpp src/window.cpp)
target_include_directories(station PUBLIC src)
target_compile_options(station PRIVATE -Wall -Wextra)
target_link_libraries(station PUBLIC Qt6::Widgets Qt6::Network Qt6::Multimedia Qt6::Concurrent ZXing::ZXing)

add_executable(aftersales-station src/main.cpp)
target_link_libraries(aftersales-station PRIVATE station)
install(TARGETS aftersales-station RUNTIME DESTINATION bin)

enable_testing()
add_executable(station-test tests/station_test.cpp)
target_link_libraries(station-test PRIVATE station Qt6::Test)
add_test(NAME station COMMAND station-test)
set_tests_properties(station PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
