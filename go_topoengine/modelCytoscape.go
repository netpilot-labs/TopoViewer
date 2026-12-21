package topoengine

type CytoTopology struct {
	CytoTopo CytoJsonTopology
	LogLevel uint32
	// ClabTopoData                     ClabTopo
	ClabTopoDataV2 ClabTopoV2

	IetfNetworSapTopoData            []byte
	IetfNetworL2TopoData             IetfNetworkTopologyL2
	IetfNetworL3TopoData             IetfNetworkTopologyL3
	IetfNetworkTopologyMultiL2L3Data []byte
	IetfNetworkTopologyGeneric       []byte
}

type CytoJsonTopology struct {
	Element []CytoJson `json:"element"`
}

type CytoJson struct {
	// Cytoscape Fields
	Data struct {
		ID             string `json:"id,omitempty"`
		Source         string `json:"source,omitempty"`
		Target         string `json:"target,omitempty"`
		Weight         string `json:"weight,omitempty"`
		Name           string `json:"name,omitempty"`
		Parent         string `json:"parent,omitempty"`
		Kind           string `json:"kind,omitempty"`
		TopoViewerRole string `json:"topoViewerRole"`
		SourceEndpoint string `json:"sourceEndpoint"`
		TargetEndpoint string `json:"targetEndpoint"`
		Lat            string `json:"lat"`
		Lng            string `json:"lng"`

		// Extra Fields
		ExtraData interface{} `json:"extraData,omitempty"`
	} `json:"data"`

	Pos struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"position"`
	Removed    bool   `json:"removed"`
	Group      string `json:"group"`
	Selected   bool   `json:"selected"`
	Selectable bool   `json:"selectable"`
	Locked     bool   `json:"locked"`
	Grabbed    bool   `json:"grabbed"`
	Grabbable  bool   `json:"grabbable"`
	Classes    string `json:"classes"`
}

// HasNode reports whether longname is a container of this lab. The routes that
// take a container name from the browser check it, so a viewer serves its own
// lab and no other container on the host.
func (cyTopo *CytoTopology) HasNode(longname string) bool {
	for _, node := range cyTopo.ClabTopoDataV2.Nodes {
		if longname != "" && node.Longname == longname {
			return true
		}
	}
	return false
}
