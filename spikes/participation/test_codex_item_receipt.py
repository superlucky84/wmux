from copy import deepcopy
from dataclasses import FrozenInstanceError, replace
import unittest

from binding import BindingError
from codex_item_receipt import SavedInputScope, reobserve_saved_input
from codex_item_receipt_probe import ItemReadRPC, turn_status
from codex_queue_receipt import digest


SID="11111111-1111-4111-8111-111111111111"
TID="22222222-2222-4222-8222-222222222222"
CID="33333333-3333-4333-8333-333333333333"
AID="44444444-4444-4444-8444-444444444444"
OTHER="55555555-5555-4555-8555-555555555555"
CONTENT=[{"type":"text","text":"한글 원문\n탭\t보존","text_elements":[]}]


def scope():
    return SavedInputScope(SID,TID,CID,digest(CONTENT),"queued-original",AID,3)


def entry(item_id="native-item-1",deferred=False):
    return {"turnId":TID,"outputDeferred":deferred,
            "item":{"id":item_id,"type":"userMessage","clientId":CID,"content":deepcopy(CONTENT)}}


class SavedItemTests(unittest.TestCase):
    def transport(self,pages,reads=None):
        calls=[]
        pages=iter(pages)
        def call(method,params):
            calls.append((method,params))
            if method=="thread/items/list": return next(pages)
            if method=="thread/items/read": return {"data":[entry()]} if reads is None else reads
            raise AssertionError("unexpected RPC")
        return call,calls

    def test_single_item_list_and_exact_read_bind_input_only(self):
        call,calls=self.transport([{"data":[entry()],"nextCursor":None}])
        result=reobserve_saved_input(call,scope())
        self.assertEqual("archived_input_observed",result["outcome"])
        self.assertEqual(digest(CONTENT),result["input_sha256"])
        self.assertEqual(["thread/items/list","thread/items/read"],[method for method,_ in calls])
        self.assertEqual(["native-item-1"],calls[-1][1]["itemIds"])
        for key in ("automatic_retry","native_queued_id_reobserved","native_attempt_or_epoch_reobserved",
                    "logical_completion_inferred","consistent_snapshot_cursor_verified"):
            self.assertFalse(result[key])
        self.assertEqual("queued-original",result["queued_id_from_original_add"])

    def test_deferral_requires_exact_full_read(self):
        listed=entry(deferred=True)
        listed["item"].pop("content")
        call,calls=self.transport([{"data":[listed],"nextCursor":None}])
        result=reobserve_saved_input(call,scope())
        self.assertTrue(result["listed_output_deferred"])
        self.assertEqual("archived_input_observed",result["outcome"])
        self.assertNotEqual(result["listed_entry_sha256"],result["read_entry_sha256"])

    def test_optional_deferral_flag_does_not_replace_content_validation(self):
        listed=entry();listed.pop("outputDeferred")
        saved=entry();saved.pop("outputDeferred")
        call,calls=self.transport([{"data":[listed],"nextCursor":None}],{"data":[saved]})
        self.assertIsNone(reobserve_saved_input(call,scope())["listed_output_deferred"])

    def test_other_tool_outputs_are_not_hydrated_or_recorded(self):
        tool={"turnId":TID,"outputDeferred":True,"item":{"id":"tool-1","type":"mcpToolCall","result":"private fake output"}}
        call,calls=self.transport([{"data":[tool],"nextCursor":"next"},{"data":[entry()],"nextCursor":None}])
        result=reobserve_saved_input(call,scope())
        self.assertEqual({"mcpToolCall":1},result["skipped_item_types"])
        self.assertNotIn("private fake output",str(result))
        self.assertEqual(["native-item-1"],calls[-1][1]["itemIds"])

    def test_complete_traversal_is_required_before_read(self):
        call,calls=self.transport([{"data":[entry()],"nextCursor":"second"},{"data":[],"nextCursor":None}])
        self.assertEqual(2,reobserve_saved_input(call,scope())["pages"])
        self.assertEqual(["thread/items/list","thread/items/list","thread/items/read"],[m for m,_ in calls])
        self.assertEqual("second",calls[1][1]["cursor"])

    def test_empty_listing_is_unconfirmed_and_never_reads_or_submits(self):
        call,calls=self.transport([{"data":[],"nextCursor":None}])
        result=reobserve_saved_input(call,scope())
        self.assertEqual("unconfirmed",result["outcome"])
        self.assertFalse(result["automatic_retry"])
        self.assertEqual(1,len(calls))

    def test_duplicate_item_or_client_across_pages_is_ambiguous(self):
        for second in (entry(),entry("another-item")):
            call,calls=self.transport([{"data":[entry()],"nextCursor":"next"},{"data":[second],"nextCursor":None}])
            with self.assertRaises(BindingError): reobserve_saved_input(call,scope())
            self.assertEqual(2,len(calls))

    def test_wrong_turn_client_content_or_unknown_fields_hold(self):
        for change in (lambda e:e.update(turnId=OTHER),lambda e:e["item"].update(clientId=OTHER),
                       lambda e:e["item"].update(clientId=[]),lambda e:e["item"]["content"][0].update(text="other"),
                       lambda e:e.update(extra="unreviewed"),lambda e:e["item"].update(extra="unreviewed"),
                       lambda e:e["item"].update(id=""),lambda e:e.update(outputDeferred=1)):
            changed=entry();change(changed)
            call,calls=self.transport([{"data":[changed],"nextCursor":None}])
            with self.assertRaises(BindingError): reobserve_saved_input(call,scope())
            self.assertEqual(1,len(calls))

    def test_unknown_end_and_bad_cursor_never_prove_complete_listing(self):
        for result in ({"data":[entry()]},{"data":None,"nextCursor":None},{"data":[],"nextCursor":True},
                       {"data":[],"nextCursor":""},{"data":[],"nextCursor":None,"extra":1}):
            call,calls=self.transport([result])
            with self.assertRaises(BindingError): reobserve_saved_input(call,scope())
        call,calls=self.transport([{"data":[],"nextCursor":"loop"}]*2)
        with self.assertRaises(BindingError): reobserve_saved_input(call,scope())
        self.assertEqual(2,len(calls))

    def test_page_item_and_argument_limits_are_enforced(self):
        call,calls=self.transport([{"data":[],"nextCursor":"one"},{"data":[],"nextCursor":"two"}])
        with self.assertRaisesRegex(BindingError,"page_limit"): reobserve_saved_input(call,scope(),max_pages=2)
        self.assertEqual(2,len(calls))
        tool={"turnId":TID,"item":{"id":"tool","type":"commandExecution"}}
        call,calls=self.transport([{"data":[tool,entry()],"nextCursor":None}])
        with self.assertRaisesRegex(BindingError,"item_limit"): reobserve_saved_input(call,scope(),max_items=1)
        for kwargs in ({"max_pages":0},{"max_pages":True},{"max_items":"1"}):
            with self.assertRaises(BindingError): reobserve_saved_input(call,scope(),**kwargs)

    def test_exact_read_must_return_one_complete_same_input(self):
        wrong_id=entry("other");wrong_turn=entry();wrong_turn["turnId"]=OTHER
        wrong_client=entry();wrong_client["item"]["clientId"]=OTHER
        wrong_content=entry();wrong_content["item"]["content"]=[]
        for response in ({"data":[]},{"data":[entry(),entry()]},{"data":[wrong_id]},{"data":[wrong_turn]},
                         {"data":[wrong_client]},{"data":[wrong_content]},{"data":[entry(deferred=True)]}):
            call,calls=self.transport([{"data":[entry()],"nextCursor":None}],response)
            with self.assertRaises(BindingError): reobserve_saved_input(call,scope())
            self.assertEqual(2,len(calls))

    def test_timeout_is_not_retried(self):
        for fail_method in ("thread/items/list","thread/items/read"):
            calls=[]
            def call(method,params):
                calls.append(method)
                if method==fail_method: raise TimeoutError("owned fake")
                return {"data":[entry()],"nextCursor":None}
            with self.assertRaises(TimeoutError): reobserve_saved_input(call,scope())
            self.assertEqual(1,calls.count(fail_method))

    def test_scope_is_immutable_and_rejects_malformed_local_binding(self):
        value=scope()
        with self.assertRaises(FrozenInstanceError): value.original_epoch=4
        for kwargs in ({"thread_id":OTHER.upper()},{"turn_id":"other"},{"client_id":None},
                       {"input_sha256":"z"*64},{"original_epoch":True},{"original_queued_id":""}):
            if kwargs=={"thread_id":OTHER.upper()}:
                kwargs={"thread_id":"AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"}
            with self.assertRaises(BindingError): replace(value,**kwargs)


class SavedItemRPCScopeTests(unittest.TestCase):
    def setUp(self):
        self.rpc=ItemReadRPC.__new__(ItemReadRPC)
        self.rpc.scope,self.rpc.expected_cwd=scope(),"/owned-original-project"
        self.rpc.metadata_bound,self.rpc.observed_item_ids=True,set()
        self.calls=[]
        def request(method,params):
            self.calls.append((method,params))
            if method=="thread/read":return {"thread":{"id":SID,"cwd":"/owned-original-project"}}
            if method=="thread/items/list":return {"data":[entry()],"nextCursor":None}
            return {"data":[entry()]}
        self.rpc._request=request

    def params(self):
        return {"threadId":SID,"turnId":TID,"limit":1,"sortDirection":"asc",
                "deferOutput":{"commandExecution":True,"mcpToolCall":True}}

    def test_all_execution_queue_and_state_writes_are_forbidden(self):
        for method in ("thread/start","thread/resume","thread/archive","thread/queue/add","thread/queue/list",
                       "thread/queue/delete","thread/queue/start","turn/start","thread/readState/update","config/batchWrite"):
            with self.subTest(method=method),self.assertRaises(BindingError): self.rpc.call(method,{"threadId":SID})
        self.assertEqual([],self.calls)

    def test_metadata_required_and_identity_drift_disables_reads(self):
        self.rpc.metadata_bound=False
        with self.assertRaises(BindingError):self.rpc.call("thread/items/list",self.params())
        self.rpc.call("thread/read",{"threadId":SID,"includeTurns":False})
        self.rpc.call("thread/items/list",self.params())
        self.rpc._request=lambda method,params:{"thread":{"id":SID,"cwd":"/other"}}
        with self.assertRaises(BindingError):self.rpc.call("thread/read",{"threadId":SID,"includeTurns":False})
        self.assertFalse(self.rpc.metadata_bound)
        with self.assertRaises(BindingError):self.rpc.call("thread/items/list",self.params())

    def test_read_only_accepts_item_id_observed_for_bound_client_and_turn(self):
        read={"threadId":SID,"turnId":TID,"itemIds":["native-item-1"]}
        with self.assertRaises(BindingError):self.rpc.call("thread/items/read",read)
        self.rpc.call("thread/items/list",self.params())
        self.rpc.call("thread/items/read",read)
        self.assertEqual(["thread/items/list","thread/items/read"],[m for m,_ in self.calls])
        for altered in (dict(read,turnId=OTHER),dict(read,threadId=OTHER),dict(read,itemIds=["other"]),dict(read,itemIds=["native-item-1"]*2)):
            with self.assertRaises(BindingError):self.rpc.call("thread/items/read",altered)
        self.assertEqual(2,len(self.calls))

    def test_unknown_page_options_or_nonboolean_deferral_are_blocked(self):
        for changed in (dict(self.params(),limit=50),dict(self.params(),cursor=""),dict(self.params(),turnId=OTHER),
                        dict(self.params(),deferOutput={"commandExecution":1,"mcpToolCall":True})):
            with self.assertRaises(BindingError):self.rpc.call("thread/items/list",changed)
        with self.assertRaises(BindingError):self.rpc.call("thread/read",{"threadId":SID,"includeTurns":0})
        self.assertEqual([],self.calls)

    def test_turn_status_is_bounded_and_not_a_logical_completion(self):
        class Fake:
            def __init__(self,rows):self.rows=rows;self.calls=[]
            def call(self,method,params):self.calls.append((method,params));return self.rows
        fake=Fake({"data":[{"id":TID,"status":"interrupted"}],"nextCursor":None})
        self.assertEqual("interrupted",turn_status(fake,scope())["status"])
        self.assertEqual("summary",fake.calls[0][1]["itemsView"])
        for rows in ({"data":[],"nextCursor":None},{"data":[{"id":TID,"status":"inProgress"}],"nextCursor":None},
                     {"data":[{"id":TID,"status":"interrupted"}]*2,"nextCursor":None}):
            with self.assertRaises(BindingError):turn_status(Fake(rows),scope())


if __name__=="__main__":unittest.main()
