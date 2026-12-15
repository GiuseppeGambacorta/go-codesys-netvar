"use strict";

const pageStatus = document.getElementById("page-status");
const inputPanel = document.getElementById("input-panel");
const outputPanel = document.getElementById("output-panel");

let inputSchema;
let outputSchema;
let inputState;
let outputValues;
let outputUpdatedAt;
let pollingOutput = false;
let outputCards = new Map();
let outputGrid;
let outputTimestamp;

async function requestJSON(url, options) {
  const response = await fetch(url, options);
  const body = await response.json();
  if (!response.ok) {
    const error = new Error(body.message || `Request failed (${response.status})`);
    error.status = response.status;
    throw error;
  }
  return body;
}

function showPageStatus(message, isError) {
  pageStatus.textContent = message;
  pageStatus.classList.toggle("error", Boolean(isError));
}

function createValueControl(variable, value, id) {
  const control = document.createElement("input");
  control.id = id;
  control.name = variable.name;
  if (variable.jsonType === "boolean") {
    control.type = "checkbox";
    control.checked = Boolean(value);
  } else if (variable.jsonType === "integer" || variable.jsonType === "number") {
    control.type = "number";
    control.step = variable.jsonType === "integer" ? "1" : "any";
    if (variable.min !== undefined) control.min = String(variable.min);
    if (variable.max !== undefined) control.max = String(variable.max);
    if (value !== undefined) control.value = String(value);
  } else {
    control.type = "text";
    if (value !== undefined) control.value = String(value);
    control.autocomplete = "off";
  }
  control.required = variable.jsonType === "integer" || variable.jsonType === "number";
  return control;
}

function appendVariableField(container, variable, value, id) {
  const label = document.createElement("label");
  label.htmlFor = id;
  label.textContent = `${variable.name} (${variable.type})`;
  container.append(label, createValueControl(variable, value, id));
}

function readControlValue(control, variable) {
  if (variable.jsonType === "boolean") return control.checked;
  if (variable.jsonType === "string") {
    const value = control.value;
    const maxLength = variable.maxLengthBytes;
    if (maxLength && new TextEncoder().encode(value).length > maxLength) {
      throw new Error(`${variable.name} exceeds its ${maxLength}-byte limit`);
    }
    return value;
  }

  if (control.value === "") throw new Error(`${variable.name} is required`);
  const value = Number(control.value);
  if (!Number.isFinite(value)) throw new Error(`${variable.name} must be a finite number`);
  if (variable.jsonType === "integer" && !Number.isInteger(value)) {
    throw new Error(`${variable.name} must be an integer`);
  }
  if (variable.min !== undefined && value < variable.min) {
    throw new Error(`${variable.name} must be at least ${variable.min}`);
  }
  if (variable.max !== undefined && value > variable.max) {
    throw new Error(`${variable.name} must be at most ${variable.max}`);
  }
  return value;
}

function renderInputPanel() {
  inputPanel.replaceChildren();
  if (!inputState) {
    renderInitializationForm();
    return;
  }
  renderInputSelector();
}

function renderInitializationForm() {
  const message = document.createElement("p");
  message.textContent = "Initialize the command state by entering a value for every input variable.";
  const form = document.createElement("form");
  const fields = document.createElement("div");
  fields.className = "fields";

  inputSchema.variables.forEach((variable, index) => {
    appendVariableField(fields, variable, undefined, `initial-${index}`);
  });

  const button = document.createElement("button");
  button.type = "submit";
  button.textContent = "Initialize and send all values";
  const status = document.createElement("p");
  status.className = "form-status";
  status.setAttribute("role", "status");
  form.append(fields, button, status);
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    try {
      const values = {};
      inputSchema.variables.forEach((variable, index) => {
        const control = form.querySelector(`#initial-${index}`);
        values[variable.name] = readControlValue(control, variable);
      });
      await sendInput(values);
      inputState = await requestJSON("/input");
      renderInputPanel();
    } catch (error) {
      status.textContent = error.message;
      status.classList.add("error");
    }
  });

  inputPanel.append(message, form);
}

function renderInputSelector() {
  const form = document.createElement("form");
  const selectLabel = document.createElement("label");
  selectLabel.htmlFor = "input-variable";
  selectLabel.textContent = "Variable to change";
  const select = document.createElement("select");
  select.id = "input-variable";

  inputSchema.variables.forEach((variable) => {
    const option = document.createElement("option");
    option.value = variable.name;
    option.textContent = `${variable.name} (${variable.type})`;
    select.append(option);
  });

  const selectedVariable = () => inputSchema.variables.find((item) => item.name === select.value);
  const fieldContainer = document.createElement("div");
  fieldContainer.className = "fields";
  const renderSelected = () => {
    const variable = selectedVariable();
    fieldContainer.replaceChildren();
    appendVariableField(fieldContainer, variable, inputState.values[variable.name], "selected-input");
  };
  select.addEventListener("change", renderSelected);
  renderSelected();

  const button = document.createElement("button");
  button.type = "submit";
  button.textContent = "Send selected value";
  const stateText = document.createElement("p");
  stateText.className = "muted";
  stateText.textContent = `Last sent: ${formatTimestamp(inputState.updatedAt)}`;
  const status = document.createElement("p");
  status.className = "form-status";
  status.setAttribute("role", "status");

  form.append(selectLabel, select, fieldContainer, button, stateText, status);
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    try {
      const variable = selectedVariable();
      const nextValues = { ...inputState.values };
      nextValues[variable.name] = readControlValue(
        form.querySelector("#selected-input"),
        variable,
      );
      await sendInput(nextValues);
      inputState = await requestJSON("/input");
      stateText.textContent = `Last sent: ${formatTimestamp(inputState.updatedAt)}`;
      status.textContent = "Input values sent.";
      status.classList.remove("error");
      renderSelected();
    } catch (error) {
      status.textContent = error.message;
      status.classList.add("error");
    }
  });
  inputPanel.append(form);
}

async function sendInput(values) {
  await requestJSON("/input", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ values }),
  });
}

function renderOutputPanel() {
  outputPanel.replaceChildren();
  outputGrid = document.createElement("div");
  outputGrid.className = "output-grid";
  outputTimestamp = document.createElement("p");
  outputTimestamp.className = "muted";
  outputCards = new Map();

  outputSchema.variables.forEach((variable) => {
    const card = document.createElement("article");
    card.className = "output-card";
    const name = document.createElement("h3");
    name.textContent = variable.name;
    const type = document.createElement("p");
    type.className = "output-type";
    type.textContent = variable.type;
    const value = document.createElement("output");
    value.className = "output-value";
    value.setAttribute("aria-live", "polite");
    card.append(name, type, value);
    outputGrid.append(card);
    outputCards.set(variable.name, value);
  });

  outputPanel.append(outputGrid, outputTimestamp);
  renderOutputValues();
}

function renderOutputValues() {
  for (const variable of outputSchema.variables) {
    const valueElement = outputCards.get(variable.name);
    if (!outputValues || !Object.prototype.hasOwnProperty.call(outputValues, variable.name)) {
      valueElement.textContent = "Waiting…";
    } else {
      valueElement.textContent = String(outputValues[variable.name]);
    }
  }
  outputTimestamp.textContent = outputUpdatedAt
    ? `Updated: ${formatTimestamp(outputUpdatedAt)}`
    : "";
}

function formatTimestamp(timestamp) {
  if (!timestamp) return "not sent yet";
  const date = new Date(timestamp);
  return Number.isNaN(date.getTime()) ? timestamp : date.toLocaleString();
}

async function pollOutput() {
  if (pollingOutput) return;
  pollingOutput = true;
  try {
    const snapshot = await requestJSON("/output");
    outputValues = snapshot.values;
    outputUpdatedAt = snapshot.updatedAt;
    renderOutputValues();
    showPageStatus("Connected to the API.", false);
  } catch (error) {
    if (error.status === 503) {
      renderOutputValues();
      showPageStatus("API ready; waiting for a controller output cycle.", false);
    } else {
      showPageStatus(error.message, true);
    }
  } finally {
    pollingOutput = false;
  }
}

async function start() {
  try {
    [inputSchema, outputSchema] = await Promise.all([
      requestJSON("/schema/input"),
      requestJSON("/schema/output"),
    ]);
    renderOutputPanel();
    try {
      inputState = await requestJSON("/input");
    } catch (error) {
      if (error.status !== 503) throw error;
    }
    renderInputPanel();
    await pollOutput();
    window.setInterval(pollOutput, 500);
  } catch (error) {
    showPageStatus(error.message, true);
  }
}

start();
