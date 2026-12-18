package domain

// GATTService is a primary service a BLE device offers.
type GATTService struct {
	UUID string
}

// GATTCharacteristic is a characteristic of a GATT service.
type GATTCharacteristic struct {
	ServiceUUID string
	UUID        string
}

// GATTDescriptor is a descriptor of a GATT characteristic.
type GATTDescriptor struct {
	ServiceUUID        string
	CharacteristicUUID string
	UUID               string
}
