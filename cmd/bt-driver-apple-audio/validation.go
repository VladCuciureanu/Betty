package main

// validateControls exposes the implemented controls, which stay planned in
// ordinary builds until real hardware has validated them. Maintainers build
// a validation driver with: go build -tags validatecontrols
var validateControls = validationBuild
