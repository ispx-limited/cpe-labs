package agent

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ispx-limited/cpe-labs/internal/paramtree"
	"github.com/ispx-limited/cpe-labs/internal/usp/codec/usp"
)

// TR-369 Table 15 error codes used by the write and lifecycle operations.
const (
	// ErrCodeResourcesExceeded is 7005, the answer when accepting more work
	// would exceed what the agent can carry. The async Operate path uses it
	// to refuse a command that already has an active Request row (TR-369
	// R-OPR.3: in-progress work is not cancelled by a repeat request, and
	// this simulator's documented choice is to refuse the repeat outright).
	ErrCodeResourcesExceeded = 7005
	// ErrCodeMessageNotSupported is 7004.
	ErrCodeMessageNotSupported = 7004
	// ErrCodeInvalidArguments is 7004 under the name TR-369 7.4 gives it,
	// for an Operate whose input arguments are malformed.
	ErrCodeInvalidArguments = 7004
	// ErrCodeParamActionFailed is 7008, for a parameter that exists and is
	// writable but whose write did not take (a type or range violation).
	ErrCodeParamActionFailed = 7008
	// ErrCodeParamReadOnly is 7010.
	ErrCodeParamReadOnly = 7010
	// ErrCodeObjectDoesNotExist is 7016.
	ErrCodeObjectDoesNotExist = 7016
	// ErrCodeObjectNotCreatable is 7017, the answer when a path exists but is
	// not a multi-instance table.
	ErrCodeObjectNotCreatable = 7017
	// ErrCodeCommandFailure is 7021, for an Operate that could not run.
	ErrCodeCommandFailure = 7021
)

// HandleSet applies a USP Set to the tree.
//
// The per-parameter `required` flag is what distinguishes USP from a CWMP SPV,
// and it is easy to get backwards: a failed REQUIRED parameter fails its whole
// object, while a failed non-required parameter is reported in that object's
// param_errs and the rest of the object still applies. allow_partial then
// decides whether one failed object fails the entire message (TR-369 7.5.2).
func HandleSet(tree *paramtree.Tree, msgID string, req *usp.Set) *usp.Msg {
	results := make([]*usp.SetResp_UpdatedObjectResult, 0, len(req.GetUpdateObjs()))

	for _, obj := range req.GetUpdateObjs() {
		objPath := obj.GetObjPath()
		result := &usp.SetResp_UpdatedObjectResult{RequestedPath: objPath}

		// A search path applies the same settings to every object it
		// resolves to, one UpdatedInstanceResult each (TR-369 7.5.2). A path
		// that resolves to nothing fails the object: there is nothing to
		// report as updated.
		targets := ExpandSearchPath(tree, objPath)
		if len(targets) == 0 {
			result.OperStatus = &usp.SetResp_UpdatedObjectResult_OperationStatus{
				OperStatus: &usp.SetResp_UpdatedObjectResult_OperationStatus_OperFailure{
					OperFailure: &usp.SetResp_UpdatedObjectResult_OperationStatus_OperationFailure{
						ErrCode: ErrCodeObjectDoesNotExist,
						ErrMsg:  fmt.Sprintf("path %q does not resolve to an object", objPath),
					},
				},
			}
			results = append(results, result)
			continue
		}

		var instResults []*usp.SetResp_UpdatedInstanceResult
		var requiredErr *usp.SetResp_ParameterError
		for _, target := range targets {
			updated := map[string]string{}
			var paramErrs []*usp.SetResp_ParameterError
			for _, setting := range obj.GetParamSettings() {
				code, msg := applyOne(tree, target+setting.GetParam(), setting.GetValue())
				if code == 0 {
					updated[setting.GetParam()] = setting.GetValue()
					continue
				}
				pe := &usp.SetResp_ParameterError{
					Param:   setting.GetParam(),
					ErrCode: code,
					ErrMsg:  msg,
				}
				if setting.GetRequired() {
					// A required failure invalidates the object: stop applying and
					// report the object as failed rather than half-written.
					requiredErr = pe
					break
				}
				paramErrs = append(paramErrs, pe)
			}
			if requiredErr != nil {
				break
			}
			instResults = append(instResults, &usp.SetResp_UpdatedInstanceResult{
				AffectedPath:  target,
				UpdatedParams: updated,
				ParamErrs:     paramErrs,
			})
		}

		if requiredErr != nil {
			result.OperStatus = &usp.SetResp_UpdatedObjectResult_OperationStatus{
				OperStatus: &usp.SetResp_UpdatedObjectResult_OperationStatus_OperFailure{
					OperFailure: &usp.SetResp_UpdatedObjectResult_OperationStatus_OperationFailure{
						ErrCode: requiredErr.GetErrCode(),
						ErrMsg: fmt.Sprintf("required parameter %q failed: %s",
							requiredErr.GetParam(), requiredErr.GetErrMsg()),
					},
				},
			}
		} else {
			result.OperStatus = &usp.SetResp_UpdatedObjectResult_OperationStatus{
				OperStatus: &usp.SetResp_UpdatedObjectResult_OperationStatus_OperSuccess{
					OperSuccess: &usp.SetResp_UpdatedObjectResult_OperationStatus_OperationSuccess{
						UpdatedInstResults: instResults,
					},
				},
			}
		}
		results = append(results, result)
	}

	return &usp.Msg{
		Header: &usp.Header{MsgId: msgID, MsgType: usp.Header_SET_RESP},
		Body: &usp.Body{MsgBody: &usp.Body_Response{Response: &usp.Response{
			RespType: &usp.Response_SetResp{SetResp: &usp.SetResp{UpdatedObjResults: results}},
		}}},
	}
}

// applyOne writes one leaf, returning a TR-369 error code and message or 0 on
// success. The tree owns type and writability enforcement, so this maps its
// refusal onto the closest USP code rather than re-deciding the rules.
func applyOne(tree *paramtree.Tree, path, raw string) (uint32, string) {
	current, err := tree.Get(path)
	if err != nil {
		return ErrCodeInvalidPath, fmt.Sprintf("path %q not found", path)
	}
	if !current.Writable {
		return ErrCodeParamReadOnly, fmt.Sprintf("path %q is read-only", path)
	}
	next := paramtree.Value{Type: current.Type, Raw: raw, Writable: current.Writable}
	if err := tree.Set(path, next); err != nil {
		return ErrCodeParamActionFailed, err.Error()
	}
	return 0, ""
}

// HandleAdd creates instances in multi-instance tables.
//
// A USP Add targets the TABLE (a path ending in "."), and the agent chooses the
// instance number, then tells the controller which one it picked via
// instantiated_path. That is the opposite of an operator picking an index, and
// it is why the response carries a path rather than just a status.
func HandleAdd(tree *paramtree.Tree, msgID string, req *usp.Add) *usp.Msg {
	results := make([]*usp.AddResp_CreatedObjectResult, 0, len(req.GetCreateObjs()))

	for _, obj := range req.GetCreateObjs() {
		objPath := obj.GetObjPath()
		result := &usp.AddResp_CreatedObjectResult{RequestedPath: objPath}

		// A search path names the table through an instance it cannot number
		// yet: "Device.BulkData.Profile.[Alias==\"x\"].Parameter." is how a
		// controller fills a row it created earlier in the same message. It
		// has to resolve to exactly one table, because one CreateObject
		// produces one instantiated path.
		tables := ExpandSearchPath(tree, objPath)
		if len(tables) != 1 {
			msg := fmt.Sprintf("path %q does not resolve to an object", objPath)
			if len(tables) > 1 {
				msg = fmt.Sprintf("path %q resolves to %d objects, Add needs exactly one", objPath, len(tables))
			}
			result.OperStatus = &usp.AddResp_CreatedObjectResult_OperationStatus{
				OperStatus: &usp.AddResp_CreatedObjectResult_OperationStatus_OperFailure{
					OperFailure: &usp.AddResp_CreatedObjectResult_OperationStatus_OperationFailure{
						ErrCode: ErrCodeObjectDoesNotExist,
						ErrMsg:  msg,
					},
				},
			}
			results = append(results, result)
			continue
		}
		tablePath := tables[0]

		instance, err := tree.AddObject(tablePath)
		if err != nil {
			result.OperStatus = &usp.AddResp_CreatedObjectResult_OperationStatus{
				OperStatus: &usp.AddResp_CreatedObjectResult_OperationStatus_OperFailure{
					OperFailure: &usp.AddResp_CreatedObjectResult_OperationStatus_OperationFailure{
						ErrCode: ErrCodeObjectNotCreatable,
						ErrMsg:  err.Error(),
					},
				},
			}
			results = append(results, result)
			continue
		}

		instancePath := strings.TrimSuffix(tablePath, ".") + "." + strconv.Itoa(instance) + "."

		// Apply the initial parameter values the controller supplied. These are
		// leaf names relative to the new instance, not full paths.
		var paramErrs []*usp.AddResp_ParameterError
		for _, setting := range obj.GetParamSettings() {
			code, msg := applyOne(tree, instancePath+setting.GetParam(), setting.GetValue())
			if code == 0 {
				continue
			}
			if setting.GetRequired() {
				// A required initial value that will not apply means the
				// instance the controller asked for does not exist as
				// specified, so roll it back rather than leave a half-built
				// object behind.
				_ = tree.DeleteObject(instancePath)
				result.OperStatus = &usp.AddResp_CreatedObjectResult_OperationStatus{
					OperStatus: &usp.AddResp_CreatedObjectResult_OperationStatus_OperFailure{
						OperFailure: &usp.AddResp_CreatedObjectResult_OperationStatus_OperationFailure{
							ErrCode: code,
							ErrMsg: fmt.Sprintf("required parameter %q failed: %s",
								setting.GetParam(), msg),
						},
					},
				}
				results = append(results, result)
				goto nextObject
			}
			paramErrs = append(paramErrs, &usp.AddResp_ParameterError{
				Param:   setting.GetParam(),
				ErrCode: code,
				ErrMsg:  msg,
			})
		}

		result.OperStatus = &usp.AddResp_CreatedObjectResult_OperationStatus{
			OperStatus: &usp.AddResp_CreatedObjectResult_OperationStatus_OperSuccess{
				OperSuccess: &usp.AddResp_CreatedObjectResult_OperationStatus_OperationSuccess{
					InstantiatedPath: instancePath,
					ParamErrs:        paramErrs,
					UniqueKeys:       uniqueKeysFor(tree, instancePath),
				},
			},
		}
		results = append(results, result)

	nextObject:
	}

	return &usp.Msg{
		Header: &usp.Header{MsgId: msgID, MsgType: usp.Header_ADD_RESP},
		Body: &usp.Body{MsgBody: &usp.Body_Response{Response: &usp.Response{
			RespType: &usp.Response_AddResp{AddResp: &usp.AddResp{CreatedObjResults: results}},
		}}},
	}
}

// uniqueKeysFor reports the identifying parameters of an instance.
//
// TR-181 marks unique keys per object in the data model, which a profile-driven
// simulator does not carry, so this reports the conventional identity leaves
// when the instance has them. A controller uses these to correlate an instance
// across sessions, so reporting the few that exist beats reporting none.
func uniqueKeysFor(tree *paramtree.Tree, instancePath string) map[string]string {
	keys := map[string]string{}
	for _, candidate := range []string{"Alias", "SSID", "MACAddress", "Name", "Interface"} {
		if v, err := tree.Get(instancePath + candidate); err == nil && v.Raw != "" {
			keys[candidate] = v.Raw
		}
	}
	if len(keys) == 0 {
		return nil
	}
	return keys
}

// HandleDelete removes instances.
func HandleDelete(tree *paramtree.Tree, msgID string, req *usp.Delete) *usp.Msg {
	results := make([]*usp.DeleteResp_DeletedObjectResult, 0, len(req.GetObjPaths()))

	for _, path := range req.GetObjPaths() {
		result := &usp.DeleteResp_DeletedObjectResult{RequestedPath: path}

		// A search path deletes every instance it resolves to; a concrete
		// path that does not exist is the one failure, because a controller
		// that asked for a specific row to go deserves to hear it was never
		// there.
		targets := ExpandSearchPath(tree, path)
		var affected []string
		var failure error
		for _, target := range targets {
			if err := tree.DeleteObject(target); err != nil {
				failure = err
				continue
			}
			affected = append(affected, target)
		}
		if len(affected) == 0 {
			if failure == nil {
				failure = fmt.Errorf("path %q does not resolve to an object", path)
			}
			result.OperStatus = &usp.DeleteResp_DeletedObjectResult_OperationStatus{
				OperStatus: &usp.DeleteResp_DeletedObjectResult_OperationStatus_OperFailure{
					OperFailure: &usp.DeleteResp_DeletedObjectResult_OperationStatus_OperationFailure{
						ErrCode: ErrCodeObjectDoesNotExist,
						ErrMsg:  failure.Error(),
					},
				},
			}
			results = append(results, result)
			continue
		}
		result.OperStatus = &usp.DeleteResp_DeletedObjectResult_OperationStatus{
			OperStatus: &usp.DeleteResp_DeletedObjectResult_OperationStatus_OperSuccess{
				OperSuccess: &usp.DeleteResp_DeletedObjectResult_OperationStatus_OperationSuccess{
					AffectedPaths: affected,
				},
			},
		}
		results = append(results, result)
	}

	return &usp.Msg{
		Header: &usp.Header{MsgId: msgID, MsgType: usp.Header_DELETE_RESP},
		Body: &usp.Body{MsgBody: &usp.Body_Response{Response: &usp.Response{
			RespType: &usp.Response_DeleteResp{DeleteResp: &usp.DeleteResp{DeletedObjResults: results}},
		}}},
	}
}

// HandleGetInstances enumerates the instances under multi-instance paths.
//
// This is the USP question CWMP answers with GetParameterNames, and the shape a
// controller needs to discover a table it did not create: which instance numbers
// exist right now, and what identifies each one.
func HandleGetInstances(tree *paramtree.Tree, msgID string, req *usp.GetInstances) *usp.Msg {
	results := make([]*usp.GetInstancesResp_RequestedPathResult, 0, len(req.GetObjPaths()))

	for _, requested := range req.GetObjPaths() {
		result := &usp.GetInstancesResp_RequestedPathResult{RequestedPath: requested}

		var instances []string
		var err error
		for _, concrete := range ExpandSearchPath(tree, requested) {
			found, fErr := instancePathsUnder(tree, concrete, req.GetFirstLevelOnly())
			if fErr != nil {
				err = fErr
				continue
			}
			instances = append(instances, found...)
		}
		if len(instances) > 0 {
			err = nil
		}
		if err != nil {
			result.ErrCode = ErrCodeInvalidPath
			result.ErrMsg = err.Error()
			results = append(results, result)
			continue
		}
		for _, instPath := range instances {
			result.CurrInsts = append(result.CurrInsts, &usp.GetInstancesResp_CurrInstance{
				InstantiatedObjPath: instPath,
				UniqueKeys:          uniqueKeysFor(tree, instPath),
			})
		}
		results = append(results, result)
	}

	return &usp.Msg{
		Header: &usp.Header{MsgId: msgID, MsgType: usp.Header_GET_INSTANCES_RESP},
		Body: &usp.Body{MsgBody: &usp.Body_Response{Response: &usp.Response{
			RespType: &usp.Response_GetInstancesResp{
				GetInstancesResp: &usp.GetInstancesResp{ReqPathResults: results},
			},
		}}},
	}
}

// instancePathsUnder finds instance objects beneath a table path.
//
// An instance is a child whose final path segment is a number, which is how
// TR-181 spells table membership. Note that Tree.Children returns FULL paths in
// ChildInfo.Name rather than bare segment names, so the segment has to be
// extracted before testing it: checking the whole path for digits silently
// matches nothing and makes every table look empty.
func instancePathsUnder(tree *paramtree.Tree, tablePath string, firstLevelOnly bool) ([]string, error) {
	children, err := tree.Children(tablePath)
	if err != nil {
		return nil, fmt.Errorf("path %q not found", tablePath)
	}
	var out []string
	for _, child := range children {
		childPath := child.Name
		if !isInstanceNumber(lastSegment(childPath)) {
			continue
		}
		if !strings.HasSuffix(childPath, ".") {
			childPath += "."
		}
		out = append(out, childPath)
		if firstLevelOnly {
			continue
		}
		// Recurse so first_level_only=false reports nested tables too, which is
		// what a controller mapping an unfamiliar device is asking for.
		grandchildren, gErr := tree.Children(childPath)
		if gErr != nil {
			continue
		}
		for _, gc := range grandchildren {
			gcPath := gc.Name
			if !strings.HasSuffix(gcPath, ".") {
				continue // a leaf parameter, not a nested object
			}
			if deeper, dErr := instancePathsUnder(tree, gcPath, false); dErr == nil {
				out = append(out, deeper...)
			}
		}
	}
	return out, nil
}

// lastSegment returns the final dotted segment of a path, ignoring a trailing
// separator: "Device.WiFi.SSID.1." yields "1".
func lastSegment(path string) string {
	trimmed := strings.TrimSuffix(path, ".")
	if i := strings.LastIndex(trimmed, "."); i >= 0 {
		return trimmed[i+1:]
	}
	return trimmed
}

func isInstanceNumber(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// HandleGetSupportedDM reports the agent's supported data model.
//
// This is how a controller discovers what a device can do without guessing from
// a vendor datasheet, and it is the USP counterpart of a CWMP
// GetParameterNames sweep. The simulator answers from the profile-built tree, so
// what it reports is exactly what it will serve.
func HandleGetSupportedDM(tree *paramtree.Tree, msgID string, req *usp.GetSupportedDM) *usp.Msg {
	results := make([]*usp.GetSupportedDMResp_RequestedObjectResult, 0, len(req.GetObjPaths()))

	for _, requested := range req.GetObjPaths() {
		result := &usp.GetSupportedDMResp_RequestedObjectResult{ReqObjPath: requested}

		var objects []*usp.GetSupportedDMResp_SupportedObjectResult
		var err error
		for _, concrete := range ExpandSearchPath(tree, requested) {
			found, fErr := supportedObjects(tree, concrete, req)
			if fErr != nil {
				err = fErr
				continue
			}
			objects = append(objects, found...)
		}
		if len(objects) > 0 {
			err = nil
		}
		if err != nil {
			result.ErrCode = ErrCodeInvalidPath
			result.ErrMsg = err.Error()
			results = append(results, result)
			continue
		}
		result.SupportedObjs = objects
		results = append(results, result)
	}

	return &usp.Msg{
		Header: &usp.Header{MsgId: msgID, MsgType: usp.Header_GET_SUPPORTED_DM_RESP},
		Body: &usp.Body{MsgBody: &usp.Body_Response{Response: &usp.Response{
			RespType: &usp.Response_GetSupportedDmResp{
				GetSupportedDmResp: &usp.GetSupportedDMResp{ReqObjResults: results},
			},
		}}},
	}
}

// supportedObjects walks the tree beneath a path and groups the parameters it
// finds under the object that holds them, which is the shape GetSupportedDM
// reports.
//
// GetSupportedDM describes the schema, not the instances (TR-369 A.4 Supported
// Data Model): a table's rows are one object, Device.WiFi.SSID.{i}., however
// many the device holds today. A USP Broker builds its view of a Service's data
// model from this answer and cannot place an instance path in it, so every
// instance number becomes {i} and the rows of a table report once.
func supportedObjects(tree *paramtree.Tree, root string, req *usp.GetSupportedDM) ([]*usp.GetSupportedDMResp_SupportedObjectResult, error) {
	type objectInfo struct {
		params []*usp.GetSupportedDMResp_SupportedParamResult
		seen   map[string]bool
		multi  bool
	}
	byObject := map[string]*objectInfo{}
	order := []string{}

	depth := -1
	if req.GetFirstLevelOnly() {
		depth = 1
	}
	err := tree.Walk(root, depth, func(path string, v paramtree.Value) error {
		objPath, leaf := splitLeaf(path)
		schema := schemaPath(objPath)
		info := byObject[schema]
		if info == nil {
			info = &objectInfo{seen: map[string]bool{}, multi: isMultiInstancePath(objPath)}
			byObject[schema] = info
			order = append(order, schema)
		}
		if req.GetReturnParams() && !info.seen[leaf] {
			info.seen[leaf] = true
			info.params = append(info.params, &usp.GetSupportedDMResp_SupportedParamResult{
				ParamName: leaf,
				Access:    paramAccess(v.Writable),
				ValueType: paramValueType(v.Type),
				// The tree observer reports every change to a subscribed
				// parameter, so any of them can be subscribed to.
				ValueChange: usp.GetSupportedDMResp_VALUE_CHANGE_ALLOWED,
			})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("path %q not found", root)
	}

	sortStrings(order)
	out := make([]*usp.GetSupportedDMResp_SupportedObjectResult, 0, len(order))
	for _, objPath := range order {
		info := byObject[objPath]
		out = append(out, &usp.GetSupportedDMResp_SupportedObjectResult{
			SupportedObjPath: objPath,
			Access:           usp.GetSupportedDMResp_OBJ_READ_ONLY,
			IsMultiInstance:  info.multi,
			SupportedParams:  info.params,
		})
	}
	return out, nil
}

// schemaPath replaces every instance number in an object path with {i}.
func schemaPath(objPath string) string {
	segs := strings.Split(objPath, ".")
	for i, s := range segs {
		if isInstanceNumber(s) {
			segs[i] = "{i}"
		}
	}
	return strings.Join(segs, ".")
}

// isMultiInstancePath reports whether an object path names an instance of a
// table, which is how a controller knows the path it just learned is one of
// many rather than a singleton.
func isMultiInstancePath(objPath string) bool {
	trimmed := strings.TrimSuffix(objPath, ".")
	i := strings.LastIndex(trimmed, ".")
	if i < 0 {
		return false
	}
	return isInstanceNumber(trimmed[i+1:])
}

func paramAccess(writable bool) usp.GetSupportedDMResp_ParamAccessType {
	if writable {
		return usp.GetSupportedDMResp_PARAM_READ_WRITE
	}
	return usp.GetSupportedDMResp_PARAM_READ_ONLY
}

// paramValueType maps the tree's BBF type onto the USP enum. The tree carries
// the xsd type a profile declared, so this is a translation rather than a guess.
func paramValueType(t paramtree.Type) usp.GetSupportedDMResp_ParamValueType {
	switch t {
	case paramtree.TypeBoolean:
		return usp.GetSupportedDMResp_PARAM_BOOLEAN
	case paramtree.TypeInt:
		return usp.GetSupportedDMResp_PARAM_INT
	case paramtree.TypeUnsignedInt:
		return usp.GetSupportedDMResp_PARAM_UNSIGNED_INT
	case paramtree.TypeUnsignedLong:
		return usp.GetSupportedDMResp_PARAM_UNSIGNED_LONG
	case paramtree.TypeHexBinary:
		return usp.GetSupportedDMResp_PARAM_HEX_BINARY
	case paramtree.TypeDateTime:
		return usp.GetSupportedDMResp_PARAM_DATE_TIME
	default:
		return usp.GetSupportedDMResp_PARAM_STRING
	}
}

// OperateFunc runs a USP command.
//
// TR-369 models Reboot, FactoryReset and the firmware commands as commands on
// the data model rather than as dedicated RPCs the way CWMP does, so one hook
// covers what CWMP needs several handlers for. The implementation decides per
// command whether it is synchronous or asynchronous:
//
//   - Synchronous: return an OperateResult carrying OutputArgs (nil is an
//     empty set) and the OperateResp reports them directly.
//   - Asynchronous: return an OperateResult carrying Async, and the agent
//     creates a Device.LocalAgent.Request row, answers the OperateResp with
//     that row's path (TR-369 R-OPR.0), and runs the operation on its own
//     goroutine.
//   - Failure: return an error. It becomes a cmd_failure in the OperateResp,
//     code 7021 unless the error is a *CommandError carrying its own code.
type OperateFunc func(command, commandKey string, inputArgs map[string]string) (*OperateResult, error)

// OperateResult is one command's outcome as decided at dispatch time.
type OperateResult struct {
	// OutputArgs is the synchronous result. Ignored when Async is set.
	OutputArgs map[string]string
	// Async, when non-nil, marks the command asynchronous.
	Async *AsyncOperation
}

// AsyncOperation describes work the agent performs after the OperateResp is
// answered. ObjPath + CommandName must re-assemble to the command path the
// controller invoked (they are carried split because the OperationComplete
// notify reports them as separate fields).
type AsyncOperation struct {
	// ObjPath is the data-model object the command lives on, with its
	// trailing dot: "Device.DeviceInfo.FirmwareImage.1.".
	ObjPath string
	// CommandName is the command leaf including parentheses: "Download()".
	CommandName string
	// Run performs the operation on its own goroutine, after the agent has
	// created the Request row. It MUST finish by calling exactly one of
	// op.Complete or op.Fail, which transition and remove the row and send
	// the OperationComplete notify; anything the implementation wants
	// ordered after that notify (events, an activation reboot) simply runs
	// after the call.
	Run func(op *AsyncOp)
	// Abort, when non-nil, is called instead of Run if the agent refused to
	// start the operation after dispatch accepted it (an active Request for
	// the same command, or a Request row that could not be created). The
	// OperateResp already reported the failure; Abort releases whatever the
	// dispatch reserved.
	Abort func()
}

// CommandError is an Operate failure with a specific TR-369 error code, for
// implementations that need to answer something more precise than the 7021
// a plain error maps to (7005 for a refused concurrent request, 7016 for a
// command on an object that does not exist).
type CommandError struct {
	Code uint32
	Msg  string
}

func (e *CommandError) Error() string { return e.Msg }

// ExpandSearchPath resolves the "*" wildcards in a USP search path into the
// concrete paths that exist in the tree right now.
//
// TR-369 7.5.1 lets a controller address a whole table generically:
// "Device.LocalAgent.Controller.*." means every instance of the Controller
// table, without the controller first having to learn which instance numbers
// exist. This is not a nicety. A controller resolving which of the agent's
// known controllers is itself asks exactly that question before it can create
// a subscription, so an agent that treats "*" as a literal segment answers
// "invalid path" and subscription setup never gets off the ground.
//
// An expression segment ("[Alias==\"x\"]", TR-369 7.5.1 search expressions)
// stands for the instances whose parameters satisfy every term. It is what
// lets a controller name a row by a unique key it chose itself, before it
// has learned the instance number the agent assigned: an Add that creates
// "Device.BulkData.Profile." with an Alias and, in the same message, fills
// "Device.BulkData.Profile.[Alias==\"x\"].Parameter." depends on it. Terms
// are "Key==value" or "Key!=value", quoted or not, joined with "&&".
func ExpandSearchPath(tree *paramtree.Tree, path string) []string {
	if !strings.ContainsAny(path, "*[") {
		return []string{path}
	}

	trailingDot := strings.HasSuffix(path, ".")
	segments := splitSearchPath(strings.TrimSuffix(path, "."))

	// Grow the set of concrete prefixes one segment at a time. A literal
	// segment appends to every prefix; a "*" or an expression fans each
	// prefix out across the instances that exist under it.
	prefixes := []string{""}
	for _, seg := range segments {
		var next []string
		for _, prefix := range prefixes {
			switch {
			case seg == "*":
				for _, inst := range childInstanceNames(tree, prefix+".") {
					next = append(next, prefix+"."+inst)
				}
			case strings.HasPrefix(seg, "["):
				terms, ok := parseSearchExpression(seg)
				if !ok {
					return nil
				}
				for _, inst := range childInstanceNames(tree, prefix+".") {
					if terms.match(tree, prefix+"."+inst+".") {
						next = append(next, prefix+"."+inst)
					}
				}
			case prefix == "":
				next = append(next, seg)
			default:
				next = append(next, prefix+"."+seg)
			}
		}
		prefixes = next
		if len(prefixes) == 0 {
			return nil
		}
	}

	out := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		if trailingDot {
			p += "."
		}
		out = append(out, p)
	}
	return out
}

// childInstanceNames lists the numeric instance names directly under a table.
func childInstanceNames(tree *paramtree.Tree, tablePath string) []string {
	children, err := tree.Children(tablePath)
	if err != nil {
		return nil
	}
	var out []string
	for _, child := range children {
		name := lastSegment(child.Name)
		if isInstanceNumber(name) {
			out = append(out, name)
		}
	}
	return out
}

// splitSearchPath splits a path on "." while keeping an expression segment
// whole, since the value inside "[Reference==\"Device.X.Y\"]" carries dots
// of its own.
func splitSearchPath(path string) []string {
	var segs []string
	var cur strings.Builder
	depth := 0
	for _, r := range path {
		switch {
		case r == '[':
			depth++
			cur.WriteRune(r)
		case r == ']':
			if depth > 0 {
				depth--
			}
			cur.WriteRune(r)
		case r == '.' && depth == 0:
			segs = append(segs, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	segs = append(segs, cur.String())
	return segs
}

// searchTerm is one comparison inside an expression segment.
type searchTerm struct {
	key   string
	value string
	equal bool
}

type searchTerms []searchTerm

// parseSearchExpression reads "[Key==\"value\"&&Other!=x]". Anything it does
// not understand reports false, and the caller resolves the path to nothing:
// a controller should learn that its expression went unrecognised rather
// than have it silently match every instance.
func parseSearchExpression(seg string) (searchTerms, bool) {
	if !strings.HasPrefix(seg, "[") || !strings.HasSuffix(seg, "]") {
		return nil, false
	}
	body := seg[1 : len(seg)-1]
	if strings.TrimSpace(body) == "" {
		return nil, false
	}
	var terms searchTerms
	for _, raw := range strings.Split(body, "&&") {
		raw = strings.TrimSpace(raw)
		equal := true
		op := strings.Index(raw, "==")
		if op < 0 {
			op = strings.Index(raw, "!=")
			equal = false
		}
		if op <= 0 {
			return nil, false
		}
		key := strings.TrimSpace(raw[:op])
		value := strings.TrimSpace(raw[op+2:])
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		}
		if key == "" {
			return nil, false
		}
		terms = append(terms, searchTerm{key: key, value: value, equal: equal})
	}
	return terms, true
}

// match reports whether the instance at instPath satisfies every term. A
// key the instance does not carry never matches, on either operator: an
// absent parameter is not "not equal", it is not there.
func (terms searchTerms) match(tree *paramtree.Tree, instPath string) bool {
	for _, t := range terms {
		v, err := tree.Get(instPath + t.key)
		if err != nil {
			return false
		}
		if (v.Raw == t.value) != t.equal {
			return false
		}
	}
	return true
}
